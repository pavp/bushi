// Bushi's Pi extension: it only relays Bushi's content and decisions; policy lives in the bushi binary.
import { spawn } from "node:child_process";
import { appendFileSync, chmodSync, readFileSync, realpathSync, renameSync, rmSync, statSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import * as piTools from "@earendil-works/pi-coding-agent";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";
import { createJobs } from "./jobs.ts";

type Reply = { block?: boolean; reason?: string; context?: string; notice?: string; reload?: boolean; confirm?: string; later?: string; ask?: string; rule?: string; mode?: string; failed?: boolean };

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
				const { reason, context, notice, confirm, later, ask, rule, mode } = reply;
				if ([reason, context, notice, confirm, later, ask, rule, mode].some((text) => text !== undefined && typeof text !== "string")) throw new Error("not a reply");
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

// speakers holds, by session id, how the extension loaded last tells the user something: a command that reloads Pi
// has a stale context afterwards, and Pi replaces what is said before the reload ends.
const speakers: Map<string, (text: string) => void> = ((globalThis as any)[Symbol.for("bushi.speakers")] ??= new Map());

// permissions holds, by session id, what the user allowed for that session.
const permissions: Map<string, Set<string>> = ((globalThis as any)[Symbol.for("bushi.permissions")] ??= new Map());

// modes holds, by session id, the permission mode of each session. It has none while the user's file cannot be read.
const modes: Map<string, string> = ((globalThis as any)[Symbol.for("bushi.modes")] ??= new Map());
const modeNames: Record<string, string> = {
	default: "ask before edits, the web and commands that change something",
	acceptEdits: "as default, but edit files of the working directory without asking",
	dontAsk: "refuse what default asks about",
	bypassPermissions: "run every call no deny or ask rule matches",
};
const rulesPath = join(agentDir, "bushi", "permissions.json");

// chosen is what the user's file says while bushi does not answer: its mode, none when it cannot be read, and whether
// it has ask rules. permissions.test.json keeps it equal to what bushi reads.
function chosen(): { mode?: string; asks: boolean } {
	try {
		const { permissions: rules } = JSON.parse(readFileSync(rulesPath, "utf8"));
		const lists = [rules.allow, rules.ask, rules.deny].map((list) => list ?? []);
		const mode = rules.defaultMode ?? "";
		if (typeof rules !== "object" || Array.isArray(rules) || !lists.every((list) => Array.isArray(list)) || [mode, ...lists.flat()].some((text) => typeof (text ?? "") !== "string")) return { asks: false };
		if (mode === "") return { mode: "bypassPermissions", asks: lists[1].length > 0 };
		return { mode: Object.hasOwn(modeNames, mode) ? mode : "default", asks: lists[1].length > 0 };
	} catch (error: any) {
		return { mode: error.code === "ENOENT" ? "bypassPermissions" : undefined, asks: false };
	}
}

// changeRules is here and not in bushi, where the agent could run it. The file may be a link.
function changeRules(change: (rules: any) => void) {
	const path = realpathSync(rulesPath);
	const file = JSON.parse(readFileSync(path, "utf8"));
	if (!chosen().mode) throw new Error("its rules cannot be read");
	const known = ["allow", "ask", "deny", "defaultMode"];
	const other = Object.keys(file.permissions).find((key) => !known.includes(key) && known.some((name) => name.toLowerCase() === key.toLowerCase()));
	if (other) throw new Error(`it has ${other} with other capitals`);
	change(file.permissions);
	// What the agent may have left there is not written through.
	rmSync(path + ".tmp", { force: true });
	writeFileSync(path + ".tmp", JSON.stringify(file, null, 2) + "\n", { mode: 0o600, flag: "wx" });
	chmodSync(path + ".tmp", statSync(path).mode);
	renameSync(path + ".tmp", path);
}

const backgroundTool = "bash_background";
// checked are the tools bushi's guards follow: they run in order, and their results are relayed.
const checked = new Set(["bash", "powershell", "edit", "write", backgroundTool]);

// Identity is the agent an instance of the extension serves, and the session it works for. It comes with the instance,
// since every agent of a session shares its process.
type Identity = { id: string; type: string; sessionId: string };

// agentSpec is what a new agent of a type is opened with.
export function agentSpec(type: string, id: string, sessionId: string) {
	const agents = JSON.parse(readFileSync(new URL("./agents.json", import.meta.url), "utf8"));
	if (!Object.hasOwn(agents, type)) throw new Error(`Bushi has no agent ${type}: launch ${Object.keys(agents).join(", ")}`);
	const { tools, skills, prompt } = agents[type] as { tools: string[]; skills: boolean; prompt: string };
	return { id, tools, skills, prompt, extension: (pi: ExtensionAPI) => bushi(pi, undefined, { id, type, sessionId }) };
}

// screens holds, by session id, how the agents of a session reach its user: its context, its questions, which wait for
// one another, and what the user was told.
type Screen = {
	ctx: ExtensionContext;
	agreed: (text: string, rule: string | undefined, signal: AbortSignal | undefined, ctx: ExtensionContext) => Promise<boolean>;
	said: { warned: boolean; told: Set<string> };
};
const screens = new Map<string, Screen>();

// bushi serves a session of the user's or, with agent, one of an agent: only its calls are checked, as the session's.
export default function bushi(pi: ExtensionAPI, timeoutMs = 5000, agent?: Identity) {
	const sessionOf = (ctx: ExtensionContext) => agent?.sessionId ?? ctx.sessionManager.getSessionId();
	const screen = () => (agent ? screens.get(agent.sessionId) : undefined);
	// userOf is the context that has the user's screen, none for an agent whose session has closed.
	const userOf = (ctx: ExtensionContext) => (agent ? screen()?.ctx : ctx);
	// told are the notices about tool calls the user has seen in this session, and warned whether they know of a failure.
	const said = screen()?.said ?? { warned: false, told: new Set<string>() };
	// tasks is what the agent was told, its launch first.
	const tasks: string[] = [];
	let ordered = false;
	let start: Promise<Reply> | undefined;
	// owed holds, by call id, what bushi said for the model that waits for that call's result.
	const owed = new Map<string, string[]>();
	const owe = (id: string, texts: string[]) => texts.length > 0 && owed.set(id, [...new Set([...(owed.get(id) ?? []), ...texts])]);
	// nested holds, by the call that made them, the calls still running, each with what its end resolves.
	const nested = new Map<string, Map<string, { ended: Promise<void>; end: () => void }>>();

	// relay never throws: Pi goes on without Bushi's answer, the failure is logged where bushi doctor reads it,
	// and the user is told once per session.
	async function relay(event: string, fields: object | (() => object), ctx: ExtensionContext): Promise<Reply> {
		try {
			const own = typeof fields === "function" ? fields() : fields;
			const reply = await run(event, { cwd: ctx.cwd, sessionId: sessionOf(ctx), ...(agent && { agentId: agent.id, agentType: agent.type }), ...own }, timeoutMs);
			try {
				if (reply.notice && !reply.reload && !(event === "tool-call" && said.told.has(reply.notice))) userOf(ctx)?.ui.notify(reply.notice, "info");
				if (reply.notice) said.told.add(reply.notice);
			} catch {} // A reload while bushi answered leaves this context stale.
			return reply;
		} catch (error) {
			failed(event, error, ctx);
			return { failed: true };
		}
	}

	function failed(event: string, error: unknown, ctx: ExtensionContext, notice = "Bushi did not answer, so its checks are not running") {
		try {
			const time = new Date().toISOString().replace(/\.\d+Z$/, "Z");
			appendFileSync(join(agentDir, "bushi", "hook.log"), `${time} ${event} ${String(error).replace(/\s+/g, " ")}\n`);
		} catch {}
		try {
			if (!said.warned) userOf(ctx)?.ui.notify(`${notice}; run bushi doctor --runtime pi`, "warning");
			said.warned = true;
		} catch {}
	}

	const permitted = (ctx: ExtensionContext) => {
		const id = sessionOf(ctx);
		return permissions.get(id) ?? permissions.set(id, new Set()).get(id)!;
	};
	const modeOf = (ctx: ExtensionContext) => modes.get(sessionOf(ctx)) ?? chosen().mode ?? "default";
	// unanswered is what happens to a call bushi did not answer about: ask, refuse, or let it run.
	const unanswered = (ctx: ExtensionContext) => {
		const mode = modeOf(ctx);
		if (mode === "dontAsk") return "refuse";
		return mode !== "bypassPermissions" || chosen().asks ? "ask" : "run";
	};
	const showMode = (ctx: ExtensionContext) => {
		const mode = modeOf(ctx);
		ctx.ui.setStatus("bushi-mode", mode === "bypassPermissions" ? undefined : `permission mode: ${mode} (F8)`);
	};
	// startIn gives the session its mode, unless it has one: a reload keeps it, and so does what the user just chose.
	const startIn = (mode: string | undefined, ctx: ExtensionContext) => {
		try {
			const id = ctx.sessionManager.getSessionId();
			if (mode && !modes.has(id)) modes.set(id, mode);
			showMode(ctx);
		} catch {} // The session has closed.
	};
	const switchTo = (mode: string, ctx: ExtensionContext) => {
		modes.set(ctx.sessionManager.getSessionId(), mode);
		showMode(ctx);
	};

	// asking ends when the user has answered every question so far: a script's calls overlap.
	let asking: Promise<unknown> = Promise.resolve();
	// agreed is whether the user lets a call run. Pi's Escape, a stopped run and a dialog that fails all refuse it.
	function agreed(text: string, rule: string | undefined, signal: AbortSignal | undefined, ctx: ExtensionContext): Promise<boolean> {
		if (agent) {
			const user = screen();
			return user ? user.agreed(`${agent.type} (${agent.id}) asks:\n\n${text}`, rule, signal, user.ctx) : Promise.resolve(false);
		}
		const answered = asking.then(async () => {
			const rules = permitted(ctx);
			if (signal?.aborted) return false;
			const added = rule?.split("\n") ?? [];
			if (rule && added.every((each) => rules.has(each))) return true;
			const session = `Yes, and do not ask again in this session: ${added.join(" and ")}`;
			const answer = await ctx.ui.select(text, ["Yes", ...(rule ? [session] : []), "No"], { signal, blockedKind: "permission" });
			if (rule && answer === session) for (const each of added) rules.add(each);
			return answer === "Yes" || (rule !== undefined && answer === session);
		}).catch(() => false);
		asking = answered;
		return answered;
	}

	const inOrder = new Set<string>();
	// unsaid holds what bushi said outside a turn until a message can carry it to the model.
	let unsaid: string[] = [];
	const message = (texts: string[]) => ({ customType: "bushi", content: texts.join("\n"), display: false });
	// sentOn is whether bushi already kept this run from ending.
	let sentOn = false;

	// notices tell how background commands ended. During a run they wait here for its next boundary: Escape empties
	// Pi's own queue.
	let notices: string[] = [];
	let running = false;
	// taking is whether Pi takes in a message of the user's: a run started then would make it refuse the message.
	let taking = false;
	let taken: ReturnType<typeof setTimeout> | undefined;
	const ended = () => ({ ...message([notices.splice(0).join("\n\n")]), display: true });
	const tell = (options: { deliverAs?: "steer"; triggerTurn: boolean }) => {
		try {
			if (notices.length > 0) pi.sendMessage(ended(), options);
		} catch {} // The session has just closed.
	};
	const wake = () => {
		if (!running && !taking) tell({ deliverAs: "steer", triggerTurn: true });
	};
	const jobs = createJobs((text) => {
		notices.push(text);
		wake();
	});
	// passed holds the background calls bushi let pass, or is still checking, that have not started: a script's
	// calls are checked at the same time, and each must count the others.
	const passed = new Set<string>();

	const shellSettings = () => {
		const { shellPath, shellCommandPrefix } = pi.getSettings();
		return { shellPath: shellPath?.replace(/^~(?=$|\/)/, homedir()), commandPrefix: shellCommandPrefix };
	};

	function registerBackgroundTools() {
		const names = [backgroundTool, "bash_output", "kill_shell"];
		const taken = pi.getAllTools().map(({ name }) => name).filter((name) => names.includes(name));
		if (taken.includes(backgroundTool)) return;
		if (taken.length > 0) throw new Error(`another extension provides ${taken.join(" and ")}`);
		inOrder.add(backgroundTool);
		const id = { type: "string", description: "Id that bash_background gave" };
		const says = (text: string) => ({ content: [{ type: "text" as const, text }], details: undefined });
		const active = pi.getActiveTools();
		pi.registerTool({
			name: backgroundTool,
			label: "Background command",
			description: "Run a shell command in the background: the call returns at once with the command's id and the path of the log its output goes to. For servers, watchers and long builds or tests; use bash for a command whose result you need before you go on. You are told when it ends, so do not wait or check for that; read its output with bash_output and stop it with kill_shell. It counts as running until every process it left with & has ended, and it is stopped when the session ends.",
			promptSnippet: "Run a shell command in the background",
			parameters: { type: "object", properties: { command: { type: "string", description: "Shell command to run" } }, required: ["command"] } as any,
			executionMode: "sequential",
			async execute(callId: string, { command }: any, _signal: unknown, _onUpdate: unknown, ctx: ExtensionContext) {
				const { id, log } = jobs.start(command, ctx.cwd, shellSettings());
				passed.delete(callId);
				return says(`Started in the background as ${id}. Its output goes to ${log}`);
			},
		});
		pi.registerTool({
			name: "bash_output",
			label: "Background output",
			description: "Read whether a command started with bash_background still runs or how it ended, and the last lines of its output.",
			promptSnippet: "Read the output of a background command",
			parameters: { type: "object", properties: { id, lines: { type: "integer", minimum: 1, description: "How many of the last lines to read, 20 by default" } }, required: ["id"] } as any,
			execute: async (_callId: string, { id, lines }: any) => says(jobs.output(id, lines)),
		});
		pi.registerTool({
			name: "kill_shell",
			label: "Stop background command",
			description: "Stop a command started with bash_background and every process it started.",
			promptSnippet: "Stop a background command",
			parameters: { type: "object", properties: { id }, required: ["id"] } as any,
			execute: async (_callId: string, { id }: any) => says(await jobs.stopOne(id)),
		});
		keepActive(active, names);
	}

	// With --tools, a registration activates every tool the option allows, even one an extension turned off.
	const keepActive = (active: string[], added: string[] = []) => pi.setActiveTools([...active, ...pi.getActiveTools().filter((name) => added.includes(name))]);

	// Pi checks every call of a message before it runs any of them, so a commit would be judged before the
	// git add sent with it. A sequential tool makes Pi check and run the message's calls one by one. A
	// tool another extension provides is left as it is, and the user is told.
	function runInOrder(ctx: ExtensionContext) {
		const others: string[] = [];
		for (const { name, sourceInfo } of pi.getAllTools()) {
			if (!checked.has(name)) continue;
			if (sourceInfo.source === "builtin") inOrder.add(name);
			else if (!inOrder.has(name)) others.push(name);
		}
		const tools: any[] = [
			piTools.createBashToolDefinition(ctx.cwd, shellSettings()),
			piTools.createPowerShellToolDefinition(ctx.cwd),
			piTools.createEditToolDefinition(ctx.cwd),
			piTools.createWriteToolDefinition(ctx.cwd),
		];
		const active = pi.getActiveTools();
		for (const tool of tools) if (inOrder.has(tool.name)) pi.registerTool({ ...tool, executionMode: "sequential" });
		keepActive(active);
		if (others.length === 0) return;
		const [provided, them] = others.length === 1 ? [`${others[0]} tool`, "it"] : [`${others.join(", ")} tools`, "them"];
		ctx.ui.notify(`Another extension provides Pi's ${provided}: Bushi checks each call to ${them}, but calls sent together are checked before any of them runs`, "warning");
	}

	pi.on("session_start", (event, ctx) => {
		if (agent) return runInOrder(ctx);
		said.warned = false;
		said.told.clear();
		unsaid = [];
		const id = ctx.sessionManager.getSessionId();
		screens.set(id, { ctx, agreed, said });
		const reason = event.reason === "reload" ? (undelivered.get(id) ?? "reload") : event.reason;
		if (reason !== "reload") undelivered.set(id, reason);
		ordered = false;
		speakers.set(id, (text) => ctx.ui.notify(text, "info"));
		// Not awaited, so Pi opens at once; the first run waits for it.
		start = relay("session-start", { reason }, ctx).then((reply) => {
			startIn(reply.mode, ctx);
			return reply;
		});
		try {
			registerBackgroundTools();
		} catch (error) {
			failed("background-tool", error, ctx, "Bushi could not add its tools for background commands");
		}
	});

	pi.on("session_shutdown", (event, ctx) => {
		if (agent) return;
		screens.delete(ctx.sessionManager.getSessionId());
		if (event.reason !== "reload") for (const kept of [permissions, modes]) kept.delete(ctx.sessionManager.getSessionId());
		clearTimeout(taken);
		return jobs.stopAll();
	});

	pi.on("input", async (event, ctx) => {
		// Only its launcher tells an agent anything.
		if (agent) return void tasks.push(event.text);
		taking = true;
		clearTimeout(taken);
		const { context } = await relay("input", { text: event.text, source: event.source }, ctx);
		if (context) unsaid.push(context);
		// Busy without a run: Pi compacts before it starts the message's.
		const compacting = () => {
			try {
				return !running && !ctx.isIdle();
			} catch {
				return false; // The session has closed, and an error in a timer would end Pi.
			}
		};
		// No run follows a message another extension handles or Pi has no model for.
		const wait = () => {
			clearTimeout(taken);
			taken = setTimeout(() => {
				if (compacting()) return wait();
				taking = false;
				wake();
			}, timeoutMs);
			taken.unref();
		};
		wait();
	});

	const relayCall = (name: string, event: any, ctx: ExtensionContext): Promise<Reply> =>
		relay(name, { piVersion: piTools.VERSION, toolName: event.toolName, toolCallId: event.toolCallId, input: event.input, isError: false, mode: ctx.mode, runningJobs: jobs.running() + passed.size, screen: userOf(ctx)?.hasUI ?? false, sessionRules: [...permitted(ctx)], permissionMode: modes.get(sessionOf(ctx)), ...(agent && { agentTasks: tasks }) }, ctx);

	pi.on("tool_execution_start", (event) => {
		if (!event.parentToolCallId) return;
		let end = () => {};
		const ended = new Promise<void>((resolve) => (end = resolve));
		const calls = nested.get(event.parentToolCallId) ?? new Map();
		nested.set(event.parentToolCallId, calls.set(event.toolCallId, { ended, end }));
	});

	pi.on("tool_execution_end", (event) => {
		passed.delete(event.toolCallId);
		if (event.parentToolCallId) nested.get(event.parentToolCallId)?.get(event.toolCallId)?.end();
	});

	// nestedEnded waits for the calls id made: a script can end while bushi still reads what one of them did.
	async function nestedEnded(id: string) {
		const calls = [...(nested.get(id)?.values() ?? [])];
		if (calls.length === 0) return;
		let timer: ReturnType<typeof setTimeout> | undefined;
		const late = new Promise((resolve) => (timer = setTimeout(resolve, timeoutMs)));
		await Promise.race([Promise.all(calls.map((call) => call.ended)), late]);
		clearTimeout(timer);
		nested.delete(id);
	}

	pi.on("tool_call", async (event, ctx) => {
		// A provider may use an id again, and what came too late for the earlier call is not about this one.
		owed.delete(event.toolCallId);
		const { signal } = ctx;
		const answer = relayCall("tool-call", event, ctx);
		if (event.toolName === backgroundTool) passed.add(event.toolCallId);
		const { block: refused, reason: why, context, ask, rule, failed: unchecked } = await answer;
		let [block, reason] = [refused, why];
		if (ask) block = !(await agreed(ask, rule, signal, ctx));
		else if (unchecked && unanswered(ctx) !== "run") {
			reason = "bushi: this call was not run: bushi could not check it, and the user did not allow it. Tell them, and that bushi doctor --runtime pi says why";
			const input = JSON.stringify(event.input).replace(/(?! )[\p{C}\p{Z}\p{Default_Ignorable_Code_Point}\u2800]/gu, (c) => `\\u${c.codePointAt(0)!.toString(16).padStart(4, "0")}`);
			block = !userOf(ctx)?.hasUI || unanswered(ctx) === "refuse" || !(await agreed(`Bushi could not check this call. Allow ${event.toolName}?\n\n${input}`, undefined, signal, ctx));
		}
		if (block) passed.delete(event.toolCallId);
		if (block) return { block: true, reason: [reason, context].filter(Boolean).join("\n") };
		if (context) owe(event.toolCallId, [context]);
	});

	pi.on("tool_result", async (event, ctx) => {
		const { context } = checked.has(event.toolName) && !event.isError ? await relayCall("tool-result", event, ctx) : {};
		if (context) owe(event.toolCallId, [context]);
		await nestedEnded(event.toolCallId);
		const texts = owed.get(event.toolCallId) ?? [];
		owed.delete(event.toolCallId);
		// The model never sees the result of a call another tool made, so its text goes up to that tool's result.
		if (event.parentToolCallId) return void owe(event.parentToolCallId, texts);
		if (texts.length === 0) return;
		const content = [...event.content, ...texts.map((text) => ({ type: "text" as const, text }))];
		// Pi drops the structured content of a result whose content is replaced alone.
		return event.structuredContent === undefined ? { content } : { content, structuredContent: event.structuredContent };
	});

	// The rest is about the user's own session.
	if (agent) return;

	const contextUsage = (ctx: ExtensionContext) => ({ usage: ctx.getContextUsage(), compaction: pi.getSettings().compaction, model: ctx.model && `${ctx.model.provider}/${ctx.model.id}` });

	pi.registerCommand("bushi:context", {
		description: "Show how full the context is, the current task and what runs in the background",
		handler: async (_args, ctx) => void (await relay("context", () => ({ ...contextUsage(ctx), jobs: jobs.listed() }), ctx)),
	});

	// Only in the terminal interface: the agent can start another Pi with a command as its prompt.
	pi.registerCommand("bushi:mode", {
		description: "Show or set what Pi runs without asking in this session: default, acceptEdits, dontAsk or bypassPermissions; add save to start new sessions in it",
		handler: async (args, ctx) => {
			if (ctx.mode !== "tui") return;
			let [mode, save, ...rest] = args.trim().split(/\s+/);
			if (!mode) {
				const options = Object.entries(modeNames).map(([name, does]) => `${name}: ${does}`);
				const picked = await ctx.ui.select(`Permission mode of this session, now ${modeOf(ctx)}`, options);
				if (!picked) return;
				mode = picked.split(":")[0];
			}
			if (!Object.hasOwn(modeNames, mode) || (save && save !== "save") || rest.length > 0)
				return ctx.ui.notify("Write /bushi:mode with default, acceptEdits, dontAsk or bypassPermissions, and save after it to start new sessions in that mode", "warning");
			switchTo(mode, ctx);
			let said = `/bushi:mode ${mode} save starts new sessions in it too`;
			try {
				if (save) changeRules((rules) => (rules.defaultMode = mode));
				if (save) said = "New sessions start in it too";
			} catch (error) {
				said = `It could not be saved for new sessions in ${rulesPath} (${error}); run bushi doctor --runtime pi`;
			}
			ctx.ui.notify(`This session is in ${mode} mode. ${said}`, "info");
		},
	});

	pi.registerCommand("bushi:permissions", {
		description: "Show the permission rules and what each does, or change them: deny, ask or allow with a rule adds it, remove takes it out",
		handler: async (args, ctx) => {
			if (ctx.mode !== "tui") return;
			const [, list = "", rule = ""] = args.trim().match(/^(\S+)\s*(.*)$/s) ?? [];
			if (list && (!["allow", "ask", "deny", "remove"].includes(list) || !rule))
				return ctx.ui.notify("Write /bushi:permissions alone, with allow, ask or deny and the rule to add, or with remove and the rule to take out", "warning");
			const own = permitted(ctx);
			const { notice, failed } = await relay("permissions", { list, rule, sessionRules: [...own], permissionMode: modes.get(ctx.sessionManager.getSessionId()) }, ctx);
			if (failed) return ctx.ui.notify("Bushi did not answer, so the rules stay as they were; run bushi doctor --runtime pi", "warning");
			if (!list || notice) return;
			try {
				let said = `Added to ${list}`;
				if (list !== "remove") {
					changeRules((rules) => (rules[list] = [...new Set([...(rules[list] ?? []), rule])]));
				} else {
					const session = own.delete(rule);
					const { permissions: rules } = JSON.parse(readFileSync(rulesPath, "utf8"));
					const lists = ["allow", "ask", "deny"].filter((name) => rules[name]?.includes(rule));
					if (!session && lists.length === 0) return ctx.ui.notify(`No rule is written ${rule}`, "warning");
					if (lists.length > 0) changeRules((rules) => lists.forEach((name) => (rules[name] = rules[name].filter((each: string) => each !== rule))));
					said = `Removed from ${[...lists, ...(session ? ["this session"] : [])].join(" and ")}`;
				}
				ctx.ui.notify(`${said}: ${rule}. It holds from the next call on`, "info");
			} catch (error) {
				ctx.ui.notify(`The rules could not be changed in ${rulesPath} (${error}); run bushi doctor --runtime pi`, "warning");
			}
		},
	});

	pi.registerShortcut("f8", {
		description: "Change the permission mode of this session",
		handler: (ctx) => {
			const names = Object.keys(modeNames);
			if (ctx.mode === "tui") switchTo(names[(names.indexOf(modeOf(ctx)) + 1) % names.length], ctx);
		},
	});

	pi.registerCommand("bushi:autocompact", {
		description: "Show or set how full the context gets before Pi compacts this model's sessions: a size such as 150k, or auto",
		handler: async (size, ctx) => {
			const asked = () => ({ ...contextUsage(ctx), size, idle: ctx.isIdle(), runningJobs: jobs.running() + passed.size });
			const { notice = "", reload, confirm, later = "" } = await relay("autocompact", asked, ctx);
			if (!reload) return;
			const id = ctx.sessionManager.getSessionId();
			if (!confirm || (ctx.hasUI && (await ctx.ui.confirm("Reload Pi now?", confirm)))) {
				speakers.delete(id);
				try {
					await ctx.reload();
				} catch {} // A run or a compaction started meanwhile.
				const speak = speakers.get(id);
				if (speak) return speak(notice);
			}
			ctx.ui.notify(later, "info");
		},
	});

	// Only a turn with tool results is followed by another model request, which the text then reaches.
	pi.on("turn_end", async (event, ctx) => {
		if (event.toolResults.length === 0) return;
		const { context } = await relay("turn-end", () => contextUsage(ctx), ctx);
		const texts = [...unsaid.splice(0), context ?? ""].filter(Boolean);
		const messages = [...(texts.length > 0 ? [message(texts)] : []), ...(notices.length > 0 ? [ended()] : [])];
		if (messages.length > 0) return { entries: [...event.entries, ...messages.map((said) => ({ type: "custom_message" as const, ...said }))] };
	});

	// answering is whether the agent loop runs: Pi also compacts before it starts and after it ends.
	let answering = false;
	const steer = (texts: string[]) => pi.sendMessage(message(texts), { deliverAs: "steer" });
	pi.on("agent_start", () => {
		answering = true;
		// A run that goes on after a compaction has no before_agent_start.
		if (unsaid.length > 0) steer(unsaid.splice(0));
	});
	pi.on("agent_end", () => {
		answering = false;
	});

	pi.on("session_compact", async (event, ctx) => {
		const { context } = await relay("compacted", {}, ctx);
		if (!context) return;
		if (event.reason === "manual") pi.sendMessage(message([context]), { triggerTurn: false });
		else if (answering) steer([context]);
		else unsaid.push(context);
	});

	pi.on("agent_settled", (event) => {
		running = false;
		// The user who pressed Escape wants no new run.
		if (event.aborted) tell({ triggerTurn: false });
		else wake();
	});

	pi.on("agent_before_settle", async (event, ctx) => {
		if (notices.length > 0 && event.outcome === "completed") return { entries: [...event.entries, { type: "custom_message" as const, ...ended() }], continue: true };
		if (sentOn) return;
		const last: any = event.context.contextMessages.findLast((message) => message.role === "assistant");
		const lastMessage = (last?.content ?? []).filter((part: any) => part.type === "text").map((part: any) => part.text).join("\n");
		const { context } = await relay("before-settle", { outcome: event.outcome, lastMessage }, ctx);
		if (!context) return;
		sentOn = true;
		return { entries: [...event.entries, { type: "custom_message" as const, ...message([context]) }], continue: true };
	});

	pi.on("before_agent_start", async (event, ctx) => {
		running = true;
		taking = false;
		clearTimeout(taken);
		// Not on agent_start, which fires again when bushi sends the run on.
		sentOn = false;
		event.systemPromptOptions.sections.bushi = instructions;
		// Not at the session's start, where an extension loaded after this one may still provide a tool.
		if (!ordered) {
			ordered = true;
			try {
				runInOrder(ctx);
			} catch (error) {
				failed("tool-order", error, ctx, "Bushi could not put Pi's tools in order: it checks each call, but calls sent together are checked before any of them runs");
			}
		}
		const reply = await start;
		start = undefined;
		// Bushi did not say it: it failed, or the file could not be read then.
		startIn(chosen().mode, ctx);
		undelivered.delete(ctx.sessionManager.getSessionId());
		const texts = [reply?.context ?? "", ...unsaid.splice(0)].filter(Boolean);
		// Pi puts it before the message that starts the run.
		tell({ triggerTurn: false });
		if (texts.length > 0) return { message: message(texts) };
	});
}
