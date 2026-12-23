// The agents a session launches: sessions of their own inside Pi's process, with only Bushi loaded. What an agent may do
// is bushi's decision. The copy of the providers and the order of closing are taken from pi-subagents 0.91.0 (MIT,
// Copyright (c) 2026 Nico Bailon; see THIRD_PARTY_NOTICES.md).
import { AsyncLocalStorage } from "node:async_hooks";
import { randomBytes } from "node:crypto";
import * as sdk from "@earendil-works/pi-coding-agent";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";

export type AgentSpec = {
	tools: string[];
	// prompt is added to Pi's own system prompt.
	prompt: string;
	// model is provider/id, the session's own when absent.
	model?: string;
	thinking?: ReturnType<ExtensionAPI["getThinkingLevel"]>;
	// extension is the only one the agent loads.
	extension: (pi: ExtensionAPI) => void;
};

export type AgentEnd = { outcome: "completed" | "failed" | "stopped"; report: string; reason?: string; tokens: number };

export type Agent = {
	id: string;
	// run gives the agent a task; it keeps what it knows from the ones before.
	run(task: string): Promise<AgentEnd>;
	stop(reason: string): Promise<void>;
	close(): Promise<void>;
};

type Owner = { fail(error: unknown): void };

// Pi ends the process on a rejection nobody handles. This listener ends only the agent it comes from. It is one for
// every copy of this module, which a reload loads again.
const key = Symbol.for("bushi.agents");
const owner: AsyncLocalStorage<Owner> = ((globalThis as any)[key] ??= ownRejections());

function ownRejections() {
	const owner = new AsyncLocalStorage<Owner>();
	process.on("unhandledRejection", (error) => {
		const agent = owner.getStore();
		if (agent) agent.fail(error);
		// Having a listener keeps Node from ending the process, so without another one that is still done here.
		else if (process.listenerCount("unhandledRejection") === 1) throw error;
	});
	return owner;
}

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));

// within waits for work for at most ms, however it ends.
async function within(ms: number, work: Promise<unknown>) {
	let timer: ReturnType<typeof setTimeout> | undefined;
	await Promise.race([work.catch(() => {}), new Promise((resolve) => (timer = setTimeout(resolve, ms)))]);
	clearTimeout(timer);
}

const reportEnd = 25_000;

// shorten keeps both ends of a report: a verdict comes last.
function shorten(report: string): string {
	const left = report.length - 2 * reportEnd;
	return left <= 0 ? report : `${report.slice(0, reportEnd)}\n\n[${left} characters left out]\n\n${report.slice(-reportEnd)}`;
}

// usableModel is the agent's model with a runtime of its own that has the session's providers, those of extensions included.
async function usableModel(spec: AgentSpec, ctx: ExtensionContext) {
	const wanted = spec.model ?? (ctx.model && `${ctx.model.provider}/${ctx.model.id}`);
	if (!wanted) throw new Error("the session has no model to give an agent: choose one with /model");
	const slash = wanted.indexOf("/");
	const [provider, id] = [wanted.slice(0, slash), wanted.slice(slash + 1)];
	const modelRuntime = await sdk.ModelRuntime.create();
	for (const registered of ctx.modelRegistry.getRegisteredProviderIds()) {
		const native = ctx.modelRegistry.getRegisteredNativeProvider(registered);
		const config = ctx.modelRegistry.getRegisteredProviderConfig(registered);
		if (native) modelRuntime.registerNativeProvider(native);
		else if (config) modelRuntime.registerProvider(registered, config);
	}
	const model = modelRuntime.getModel(provider, id);
	if (!model) throw new Error(`an agent cannot use ${wanted}: Pi does not have it outside this session, as with a virtual model. Choose another with /model`);
	if (!(await modelRuntime.checkAuth(provider))) throw new Error(`an agent cannot use ${wanted}: ${provider} has no credentials outside this session, as with a key given when Pi starts. Save them with /login`);
	return { model, modelRuntime };
}

// createAgents keeps the agents of one session. limitMs is how long an agent may take to stop, and again to close.
export function createAgents(limitMs = 3000) {
	const live = new Set<Agent>();
	let closings = 0;

	async function open(spec: AgentSpec, ctx: ExtensionContext): Promise<Agent> {
		const before = closings;
		const { model, modelRuntime } = await usableModel(spec, ctx);
		const { cwd } = ctx;
		const agentDir = sdk.getAgentDir();
		const settingsManager = sdk.SettingsManager.create(cwd, agentDir, { projectTrusted: ctx.isProjectTrusted() });
		let stopped: string | undefined;
		// interrupt ends the run in progress without waiting for the session.
		let interrupt = (_end: AgentEnd) => {};
		const end = (outcome: AgentEnd["outcome"], report: string, reason?: string): AgentEnd => ({ outcome, report, ...(reason && { reason }), tokens: session.getSessionStats().tokens.total });
		const self: Owner = {
			fail(error) {
				interrupt(end("failed", "", message(error)));
				void session.abort().catch(() => {});
			},
		};
		const { session } = await owner.run(self, async () => {
			const resourceLoader = new sdk.DefaultResourceLoader({
				cwd, agentDir, settingsManager, noExtensions: true, noSkills: true, noPromptTemplates: true, noThemes: true,
				appendSystemPrompt: [spec.prompt],
				extensionFactories: [{ name: "bushi", factory: spec.extension }],
			});
			await resourceLoader.reload();
			const made = await sdk.createAgentSession({
				cwd, agentDir, modelRuntime, model, resourceLoader, settingsManager, tools: spec.tools, thinkingLevel: spec.thinking,
				sessionManager: sdk.SessionManager.inMemory(cwd),
				sessionStartEvent: { type: "session_start", reason: "startup" },
			});
			await made.session.bindExtensions({ mode: "print" });
			return made;
		});

		async function answer(task: string): Promise<AgentEnd> {
			try {
				await session.prompt(task);
			} catch (error) {
				return stopped === undefined ? end("failed", "", message(error)) : end("stopped", "", stopped);
			}
			if (stopped !== undefined) return end("stopped", "", stopped);
			const last: any = session.messages.findLast((said: any) => said.role === "assistant");
			if (last?.stopReason === "error" || last?.stopReason === "aborted") return end("failed", "", last.errorMessage ?? last.stopReason);
			const report = session.getLastAssistantText();
			return report ? end("completed", shorten(report)) : end("failed", "", "it ended without a report");
		}

		const agent: Agent = {
			id: `agent_${randomBytes(3).toString("hex")}`,
			async run(task) {
				if (stopped !== undefined) return end("stopped", "", stopped);
				const interrupted = new Promise<AgentEnd>((resolve) => (interrupt = resolve));
				return Promise.race([interrupted, owner.run(self, () => answer(task))]);
			},
			async stop(reason) {
				stopped ??= reason;
				await within(limitMs, session.abort());
				interrupt(end("stopped", "", stopped));
			},
			async close() {
				if (!live.delete(agent)) return;
				await agent.stop("it was closed");
				// Disposing leaves its extension without a context, so it hears of the end before.
				await within(limitMs, owner.run(self, async () => session.extensionRunner.emit({ type: "session_shutdown", reason: "quit" })));
				session.dispose();
			},
		};
		live.add(agent);
		if (closings !== before) {
			await agent.close();
			throw new Error("the session closed while the agent was starting");
		}
		return agent;
	}

	return {
		open,
		async closeAll() {
			closings++;
			await Promise.all([...live].map((agent) => agent.close()));
		},
	};
}
