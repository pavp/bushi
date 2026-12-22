// Bushi's Pi extension: it only relays Bushi's content and decisions; policy lives in the bushi binary.
import { spawn } from "node:child_process";
import { appendFileSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";

type Reply = { block?: boolean; reason?: string; context?: string; notice?: string };

// Read once per load, so an upgrade during a session never changes its system prompt and drops the cache.
const instructions = readFileSync(new URL("./instructions.md", import.meta.url), "utf8").trim();
const { bin } = JSON.parse(readFileSync(new URL("./bushi.json", import.meta.url), "utf8")) as { bin: string };
// The package lives in <agent directory>/bushi/package.
const agentDir = fileURLToPath(new URL("../..", import.meta.url));

// run answers what bushi replies to one event, nothing included; it rejects when bushi did not answer.
function run(event: string, payload: object, timeoutMs: number): Promise<Reply> {
	return new Promise((resolve, reject) => {
		const child = spawn(bin, ["hook", "--runtime", "pi", event], {
			env: { ...process.env, PI_CODING_AGENT_DIR: agentDir },
			stdio: ["pipe", "pipe", "ignore"],
		});
		child.on("error", (error) => {
			clearTimeout(timer);
			reject(error);
		});
		const timer = setTimeout(() => {
			child.kill("SIGKILL");
			child.stdout?.destroy();
			reject(new Error(`no answer in ${timeoutMs} ms`));
		}, timeoutMs);
		// Out of file descriptors, Node gives a child without pipes and reports the error afterwards.
		if (!child.stdout) return;
		let out = "";
		child.stdout.setEncoding("utf8").on("data", (text) => (out += text));
		// A bushi that exits without reading its input breaks the pipe; its exit code tells what happened.
		child.stdin.on("error", () => {});
		child.on("close", (code, signal) => {
			clearTimeout(timer);
			if (code !== 0) return reject(new Error(`exit ${code ?? signal}`));
			try {
				const reply = out.trim() === "" ? {} : JSON.parse(out);
				if (reply === null || typeof reply !== "object") throw new Error("not an object");
				resolve(reply);
			} catch (error) {
				reject(new Error(`unreadable answer: ${error}`));
			}
		});
		child.stdin.end(JSON.stringify(payload));
	});
}

// undelivered holds, by session id, why each session that has had no run yet started. It outlives this module,
// since a reload replaces the instance that was holding the answer for the first run.
const undelivered: Map<string, string> = ((globalThis as any)[Symbol.for("bushi.undelivered")] ??= new Map());

// checked are the tools whose calls bushi reads.
const checked = new Set(["bash", "powershell", "edit", "write"]);

export default function bushi(pi: ExtensionAPI, timeoutMs = 5000) {
	let warned = false;
	let start: Promise<Reply> | undefined;
	// owed holds, by call id, what bushi said for the model that waits for that call's result.
	const owed = new Map<string, string[]>();
	const owe = (id: string, texts: string[]) => texts.length > 0 && owed.set(id, [...(owed.get(id) ?? []), ...texts]);

	// relay never throws: Pi goes on without Bushi's answer, the failure is logged where bushi doctor reads it,
	// and the user is told once per session.
	async function relay(event: string, fields: object, ctx: ExtensionContext): Promise<Reply> {
		try {
			const reply = await run(event, { cwd: ctx.cwd, sessionId: ctx.sessionManager.getSessionId(), ...fields }, timeoutMs);
			try {
				if (reply.notice) ctx.ui.notify(reply.notice, "info");
			} catch {} // A reload while bushi answered leaves this context stale.
			return reply;
		} catch (error) {
			try {
				const time = new Date().toISOString().replace(/\.\d+Z$/, "Z");
				appendFileSync(join(agentDir, "bushi", "hook.log"), `${time} ${event} ${String(error).replace(/\s+/g, " ")}\n`);
			} catch {}
			try {
				if (!warned) ctx.ui.notify("Bushi did not answer, so its checks are not running; run bushi doctor --runtime pi", "warning");
				warned = true;
			} catch {}
			return {};
		}
	}

	pi.on("session_start", (event, ctx) => {
		warned = false;
		const id = ctx.sessionManager.getSessionId();
		const reason = event.reason === "reload" ? (undelivered.get(id) ?? "reload") : event.reason;
		if (reason !== "reload") undelivered.set(id, reason);
		// Not awaited, so Pi opens at once; the first run waits for it.
		start = relay("session-start", { reason }, ctx);
	});

	pi.on("input", async (event, ctx) => {
		await relay("input", { text: event.text, source: event.source }, ctx);
	});

	const relayCall = (name: string, event: any, ctx: ExtensionContext): Promise<Reply> | Reply =>
		checked.has(event.toolName) && !event.isError
			? relay(name, { toolName: event.toolName, toolCallId: event.toolCallId, input: event.input, isError: false }, ctx)
			: {};

	pi.on("tool_call", async (event, ctx) => {
		const { block, reason, context } = await relayCall("tool-call", event, ctx);
		if (block) return { block: true, reason: [reason, context].filter(Boolean).join("\n") };
		if (context) owe(event.toolCallId, [context]);
	});

	pi.on("tool_result", async (event, ctx) => {
		const { context } = await relayCall("tool-result", event, ctx);
		if (context) owe(event.toolCallId, [context]);
		const texts = owed.get(event.toolCallId) ?? [];
		owed.delete(event.toolCallId);
		// The model never sees the result of a call another tool made, so its text goes up to that tool's result.
		if (event.parentToolCallId) return void owe(event.parentToolCallId, texts);
		if (texts.length === 0) return;
		const content = [...event.content, ...texts.map((text) => ({ type: "text" as const, text }))];
		// Pi drops the structured content of a result whose content is replaced alone.
		return event.structuredContent === undefined ? { content } : { content, structuredContent: event.structuredContent };
	});

	pi.on("before_agent_start", async (event, ctx) => {
		event.systemPromptOptions.sections.bushi = instructions;
		const reply = await start;
		start = undefined;
		undelivered.delete(ctx.sessionManager.getSessionId());
		if (reply?.context) return { message: { customType: "bushi", content: reply.context, display: false } };
	});
}
