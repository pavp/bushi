// Run by TestTheAgentSessions in extension_test.go: agent sessions against a fake Pi SDK.
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { copyFileSync, mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { pathToFileURL } from "node:url";

const dir = mkdtempSync(join(tmpdir(), "bushi-agents-"));
const lib = join(dir, "node_modules", "@earendil-works", "pi-coding-agent");
mkdirSync(lib, { recursive: true });
writeFileSync(join(lib, "package.json"), '{"type":"module","exports":"./index.js"}');
// The fake keeps what each session was made with in made; a session answers as fake.answer says.
writeFileSync(join(lib, "index.js"), `
	export const fake = globalThis.fakePi = { made: [], answer: undefined, authorized: ["own", "acme", "native"], shutdown: async () => {} };
	export const getAgentDir = () => "/agent";
	export const SettingsManager = { create: (cwd, agentDir, options) => ({ cwd, agentDir, ...options }) };
	export const SessionManager = { inMemory: (cwd) => ({ cwd, inMemory: true }) };
	export class DefaultResourceLoader {
		constructor(options) { this.options = options; }
		async reload() { this.reloaded = true; }
	}
	export class ModelRuntime {
		static async create() { return new ModelRuntime(); }
		models = [{ provider: "own", id: "m" }];
		registerProvider(id, config) { this.models.push(...config.models.map((model) => ({ provider: id, id: model.id }))); }
		registerNativeProvider(provider) { this.models.push({ provider: provider.id, id: "n" }); }
		getModel(provider, id) { return this.models.find((model) => model.provider === provider && model.id === id); }
		async checkAuth(provider) { return fake.authorized.includes(provider) ? {} : undefined; }
	}
	export async function createAgentSession(options) {
		const session = {
			options, messages: [], events: [], aborted: false, disposed: false,
			extensionRunner: { emit: async (event) => { session.events.push(event); await fake.shutdown(); } },
			bindExtensions: async (bindings) => { session.bindings = bindings; },
			prompt: async (task) => { const message = await fake.answer(task, session); if (message) session.messages.push({ role: "assistant", ...message }); },
			abort: async () => { session.aborted = true; await session.onAbort?.(); },
			getLastAssistantText: () => session.messages.at(-1)?.text,
			getSessionStats: () => ({ tokens: { total: 7 } }),
			dispose: () => { session.disposed = true; },
		};
		fake.made.push(session);
		return { session };
	}
`);
copyFileSync(new URL("./agents.ts", import.meta.url), join(dir, "agents.ts"));
await import(pathToFileURL(join(lib, "index.js")));
const { createAgents } = await import(pathToFileURL(join(dir, "agents.ts")));
const fake = globalThis.fakePi;

const registry = {
	getRegisteredProviderIds: () => ["acme", "native"],
	getRegisteredNativeProvider: (id) => (id === "native" ? { id } : undefined),
	getRegisteredProviderConfig: (id) => (id === "acme" ? { models: [{ id: "a" }] } : undefined),
};
const ctx = (provider = "acme", id = "a") => ({ cwd: "/repo", model: { provider, id }, modelRegistry: registry, isProjectTrusted: () => false });
const spec = { tools: ["read", "bash"], prompt: "You explore.", thinking: "low", extension: () => {} };
const answers = (text) => (fake.answer = async () => ({ text, stopReason: "stop" }));
const never = () => new Promise(() => {});

test("an agent works with a provider an extension registered, with only its own extension, tools and prompt", async () => {
	answers("found it");
	for (const [provider, id] of [["acme", "a"], ["native", "n"], ["own", "m"]]) {
		const agent = await createAgents().open(spec, ctx(provider, id));
		assert.deepEqual(await agent.run("look"), { outcome: "completed", report: "found it", tokens: 7 });
		const { options, bindings } = fake.made.at(-1);
		assert.deepEqual([options.model, options.tools, options.thinkingLevel, options.cwd, options.sessionManager.inMemory], [{ provider, id }, ["read", "bash"], "low", "/repo", true]);
		const loaded = options.resourceLoader;
		assert.ok(loaded.reloaded && loaded.options.noExtensions && loaded.options.noSkills && loaded.options.noPromptTemplates);
		assert.deepEqual([loaded.options.extensionFactories.length, loaded.options.appendSystemPrompt, loaded.options.settingsManager.projectTrusted], [1, ["You explore."], false]);
		assert.equal(bindings.mode, "print");
		await agent.close();
	}
});

test("its own model replaces the session's", async () => {
	answers("ok");
	const agent = await createAgents().open({ ...spec, model: "own/m" }, ctx());
	assert.deepEqual(fake.made.at(-1).options.model, { provider: "own", id: "m" });
	await agent.close();
});

test("a model an agent cannot use is refused with the reason", async () => {
	const made = fake.made.length;
	await assert.rejects(createAgents().open(spec, ctx("acme", "virtual")), /acme\/virtual.*virtual model/);
	fake.authorized = ["own"];
	await assert.rejects(createAgents().open(spec, ctx()), /acme.*no credentials.*\/login/);
	fake.authorized = ["own", "acme", "native"];
	await assert.rejects(createAgents().open(spec, { ...ctx(), model: undefined }), /no model/);
	assert.equal(fake.made.length, made);
});

test("an agent that fails ends with its reason", async () => {
	const agent = await createAgents().open(spec, ctx());
	fake.answer = async () => ({ stopReason: "error", errorMessage: "400: no" });
	assert.deepEqual(await agent.run("x"), { outcome: "failed", report: "", reason: "400: no", tokens: 7 });
	fake.answer = async () => { throw new Error("cannot start"); };
	assert.equal((await agent.run("x")).reason, "cannot start");
	fake.answer = async () => ({ stopReason: "stop", text: "" });
	assert.match((await agent.run("x")).reason, /without a report/);
	await agent.close();
});

// alone runs code in a Node of its own, since the test runner handles rejections itself.
function alone(code) {
	const { status, stdout, stderr } = spawnSync(process.execPath, ["--input-type=module", "-e", `
		import "@earendil-works/pi-coding-agent";
		const { createAgents } = await import("./agents.ts");
		const fake = globalThis.fakePi;
		const ctx = { cwd: "/repo", model: { provider: "own", id: "m" }, modelRegistry: { getRegisteredProviderIds: () => [] }, isProjectTrusted: () => true };
		const spec = { tools: [], prompt: "", extension: () => {} };
		const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
		${code}`], { cwd: dir, encoding: "utf8", timeout: 20_000 });
	return { status, stdout, stderr };
}

test("a rejection nobody handles ends only the agent it comes from", () => {
	const { status, stdout, stderr } = alone(`
		const agents = createAgents();
		const [bad, good] = [await agents.open(spec, ctx), await agents.open(spec, ctx)];
		fake.answer = async (task) => {
			if (task === "bad") setTimeout(() => void Promise.reject(new Error("stray")), 5);
			await sleep(60);
			return { text: "fine", stopReason: "stop" };
		};
		console.log(JSON.stringify(await Promise.all([bad.run("bad"), good.run("good")])));
		await agents.closeAll();`);
	assert.equal(status, 0, stderr);
	assert.deepEqual(JSON.parse(stdout), [{ outcome: "failed", report: "", reason: "stray", tokens: 7 }, { outcome: "completed", report: "fine", tokens: 7 }]);
});

test("a rejection that comes from no agent is still Pi's to handle", () => {
	const stray = 'void Promise.reject(new Error("not ours")); await sleep(20); console.log("alive");';
	const ends = alone(stray);
	assert.deepEqual([ends.status, ends.stdout], [1, ""]);
	assert.match(ends.stderr, /not ours/);
	const handled = alone('process.on("unhandledRejection", () => {});' + stray);
	assert.deepEqual([handled.status, handled.stdout], [0, "alive\n"]);
	// A reload loads the module again and must not add a second listener, which would hide the rejection.
	const reloaded = alone('await import("./agents.ts?again");' + stray);
	assert.equal(reloaded.status, 1);
});

test("a stopped agent gives control back even when it does not answer", async () => {
	const agent = await createAgents(50).open(spec, ctx());
	fake.answer = never;
	const session = fake.made.at(-1);
	session.onAbort = never;
	const end = agent.run("x");
	await agent.stop("the user stopped it");
	assert.deepEqual(await end, { outcome: "stopped", report: "", reason: "the user stopped it", tokens: 7 });
	assert.ok(session.aborted);
	await agent.close();
	assert.equal((await agent.run("again")).outcome, "stopped");
});

test("closing tells its extension first, waits only so long, and closes all", async () => {
	const agents = createAgents(50);
	await agents.open(spec, ctx());
	await agents.open(spec, ctx());
	fake.shutdown = never;
	await agents.closeAll();
	fake.shutdown = async () => {};
	for (const session of fake.made.slice(-2)) assert.deepEqual([session.events, session.disposed], [[{ type: "session_shutdown", reason: "quit" }], true]);
});

test("an agent still starting when the session closes does not stay", async () => {
	const agents = createAgents();
	const opening = agents.open(spec, ctx());
	await agents.closeAll();
	await assert.rejects(opening, /closed while the agent was starting/);
	assert.ok(fake.made.at(-1).disposed);
});

test("a long report keeps its start and its end", async () => {
	answers("START" + "x".repeat(200_000) + "Verdict: pass");
	const agent = await createAgents().open(spec, ctx());
	const { report } = await agent.run("x");
	assert.ok(report.length < 51_000 && report.startsWith("START") && report.endsWith("Verdict: pass"));
	assert.match(report, /\d+ characters left out/);
	await agent.close();
});
