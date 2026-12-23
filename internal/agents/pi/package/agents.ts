// The agents a session launches: sessions of their own inside Pi's process, with only Bushi loaded. What an agent may do
// is bushi's decision. The copy of the providers and the order of closing are taken from pi-subagents 0.91.0 (MIT,
// Copyright (c) 2026 Nico Bailon; see THIRD_PARTY_NOTICES.md).
import { AsyncLocalStorage } from "node:async_hooks";
import * as sdk from "@earendil-works/pi-coding-agent";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";

export type AgentSpec = {
	// id is given by whoever launches the agent, since bushi hears of the launch before the agent starts.
	id: string;
	tools: string[];
	// skills is whether the agent is told of the user's skills.
	skills: boolean;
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
	// starting has, for each agent not yet open, what gives its start up and when that is over.
	const starting = new Map<() => void, Promise<unknown>>();

	// shut ends a session. Disposing leaves its extension without a context, so it hears of the end before.
	async function shut(session: sdk.AgentSession, self: Owner) {
		await within(limitMs, owner.run(self, async () => session.extensionRunner.emit({ type: "session_shutdown", reason: "quit" })));
		session.dispose();
	}

	// start makes the session of an agent. It ends on refused too, since a handler of its extension may never return.
	async function start(spec: AgentSpec, ctx: ExtensionContext, self: Owner, refused: Promise<never>) {
		let session: sdk.AgentSession | undefined;
		let over = false;
		const making = owner.run(self, async () => {
			const { model, modelRuntime } = await usableModel(spec, ctx);
			const { cwd } = ctx;
			const agentDir = sdk.getAgentDir();
			const settingsManager = sdk.SettingsManager.create(cwd, agentDir, { projectTrusted: ctx.isProjectTrusted() });
			const resourceLoader = new sdk.DefaultResourceLoader({
				cwd, agentDir, settingsManager, noExtensions: true, noSkills: !spec.skills, noPromptTemplates: true, noThemes: true,
				appendSystemPrompt: [spec.prompt],
				extensionFactories: [{ name: "bushi", factory: spec.extension }],
			});
			await resourceLoader.reload();
			// Pi goes on without an extension that does not load, and the agent would work without Bushi's checks.
			const [unloaded] = resourceLoader.getExtensions().errors;
			if (unloaded) throw new Error(unloaded.error);
			const made = await sdk.createAgentSession({
				cwd, agentDir, modelRuntime, model, resourceLoader, settingsManager, tools: spec.tools, thinkingLevel: spec.thinking,
				sessionManager: sdk.SessionManager.inMemory(cwd),
				sessionStartEvent: { type: "session_start", reason: "startup" },
			});
			if (over) return made.session.dispose();
			session = made.session;
			await session.bindExtensions({ mode: "print", onError: ({ event, error }: { event: string; error: string }) => event === "session_start" && self.fail(new Error(error)) });
		});
		try {
			await Promise.race([refused, making]);
			return session!;
		} catch (error) {
			over = true;
			if (session) await shut(session, self);
			throw error;
		}
	}

	async function opened(spec: AgentSpec, ctx: ExtensionContext, self: Owner, refused: Promise<never>, failure: () => Error | undefined): Promise<Agent> {
		const session = await start(spec, ctx, self, refused);
		// The start may have been given up just as it ended.
		const late = failure();
		if (late) {
			await shut(session, self);
			throw late;
		}
		const { id } = spec;
		type Cut = Pick<AgentEnd, "outcome" | "reason">;
		// work is the task in progress until Pi is done with it, which may be after its end was given; cut is why it was ended.
		type Work = { cut?: Cut; give: (end: AgentEnd) => void; done: Promise<unknown> };
		let work: Work | undefined;
		let stopped: string | undefined;
		let closing: Promise<void> | undefined;
		const end = (outcome: AgentEnd["outcome"], report: string, reason?: string): AgentEnd => ({ outcome, report, ...(reason && { reason }), tokens: session.getSessionStats().tokens.total });

		// cut ends the task in progress, and gives control back when Pi does not end it in time.
		async function cut(why: Cut) {
			const cutting = work;
			if (!cutting) return;
			cutting.cut ??= why;
			await within(limitMs, Promise.all([session.abort(), cutting.done]));
			cutting.give(end(cutting.cut.outcome, "", cutting.cut.reason));
		}
		self.fail = (error) => void cut({ outcome: "failed", reason: message(error) });
		// Pi has nothing to abort while a prompt waits for its hooks, and starts to work after them.
		session.subscribe((event: { type: string }) => {
			if (event.type === "agent_start" && work?.cut) void session.abort().catch(() => {});
		});

		async function answer(task: string): Promise<AgentEnd> {
			try {
				await session.prompt(task);
			} catch (error) {
				return end("failed", "", message(error));
			}
			const last: any = session.messages.findLast((said: any) => said.role === "assistant");
			if (last?.stopReason === "error" || last?.stopReason === "aborted") return end("failed", "", last.errorMessage ?? last.stopReason);
			const report = session.getLastAssistantText();
			return report ? end("completed", shorten(report)) : end("failed", "", "it ended without a report");
		}

		const agent: Agent = {
			id,
			async run(task) {
				if (stopped !== undefined) return end("stopped", "", stopped);
				if (work) throw new Error(`${id} is already working on a task`);
				const { promise, resolve } = Promise.withResolvers<AgentEnd>();
				const mine: Work = (work = { give: resolve, done: Promise.resolve() });
				mine.done = owner.run(self, () => answer(task)).then((answered) => {
					work = undefined;
					resolve(mine.cut ? end(mine.cut.outcome, "", mine.cut.reason) : answered);
				});
				return promise;
			},
			async stop(reason) {
				stopped ??= reason;
				await cut({ outcome: "stopped", reason: stopped });
			},
			close: () =>
				(closing ??= (async () => {
					await agent.stop("it was closed");
					await shut(session, self);
					live.delete(agent);
				})()),
		};
		live.add(agent);
		return agent;
	}

	return {
		async open(spec: AgentSpec, ctx: ExtensionContext): Promise<Agent> {
			const { promise: refused, reject } = Promise.withResolvers<never>();
			refused.catch(() => {});
			let failure: Error | undefined;
			const refuse = (error: unknown) => reject((failure ??= error instanceof Error ? error : new Error(message(error))));
			const giveUp = () => refuse(new Error("the session closed while the agent was starting"));
			const opening = opened(spec, ctx, { fail: refuse }, refused, () => failure);
			starting.set(giveUp, opening.catch(() => {}));
			try {
				return await opening;
			} finally {
				starting.delete(giveUp);
			}
		},
		async closeAll() {
			for (const giveUp of starting.keys()) giveUp();
			await Promise.all([...starting.values(), ...[...live].map((agent) => agent.close())]);
		},
	};
}
