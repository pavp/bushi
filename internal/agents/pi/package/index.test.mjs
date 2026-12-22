// Run by TestTheExtension in extension_test.go: the extension against a fake Pi and a fake bushi.
import assert from "node:assert/strict";
import { chmodSync, copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { pathToFileURL } from "node:url";

// session loads the extension from an agent directory whose bushi is the shell script given, null for none.
async function session(script, { timeoutMs = 5000, hasUI = true } = {}) {
	const agentDir = realpathSync(mkdtempSync(join(tmpdir(), "bushi-pi-")));
	const pkg = join(agentDir, "bushi", "package");
	mkdirSync(pkg, { recursive: true });
	const bin = join(agentDir, "fake-bushi");
	if (script !== null) {
		writeFileSync(bin, "#!/bin/sh\n" + script);
		chmodSync(bin, 0o755);
	}
	copyFileSync(new URL("./index.ts", import.meta.url), join(pkg, "index.ts"));
	writeFileSync(join(pkg, "instructions.md"), "be careful\n");
	writeFileSync(join(pkg, "bushi.json"), JSON.stringify({ bin }));
	const handlers = {};
	const notices = [];
	const { default: extension } = await import(pathToFileURL(join(pkg, "index.ts")).href);
	extension({ on: (name, handler) => (handlers[name] = handler) }, timeoutMs);
	const ctx = { cwd: agentDir, hasUI, ui: { notify: (text, level) => notices.push([level, text]) }, sessionManager: { getSessionId: () => "s1" } };
	const start = () => {
		const event = { systemPromptOptions: { sections: {} } };
		return Promise.resolve(handlers.before_agent_start(event, ctx)).then((result) => ({ event, result }));
	};
	return { agentDir, notices, start, emit: (name, event) => handlers[name](event, ctx), log: () => (existsSync(join(agentDir, "bushi", "hook.log")) ? readFileSync(join(agentDir, "bushi", "hook.log"), "utf8") : "") };
}

const record = 'cat > "$PI_CODING_AGENT_DIR/$4.json"; echo "$@" > "$PI_CODING_AGENT_DIR/$4.args"\n';

test("the session start reaches the model once, and the notice reaches the user", async () => {
	const s = await session(record + `[ "$4" = session-start ] && echo '{"context":"the task","notice":"look"}'\nexit 0\n`);
	s.emit("session_start", { reason: "startup" });
	const first = await s.start();
	assert.equal(first.event.systemPromptOptions.sections.bushi, "be careful");
	assert.equal(first.result.message.content, "the task");
	assert.equal((await s.start()).result, undefined);
	assert.deepEqual(s.notices, [["info", "look"]]);
	assert.equal(readFileSync(join(s.agentDir, "session-start.args"), "utf8").trim(), "hook --runtime pi session-start");
	assert.deepEqual(JSON.parse(readFileSync(join(s.agentDir, "session-start.json"), "utf8")), { cwd: s.agentDir, sessionId: "s1", reason: "startup" });
});

test("what the user types is relayed before the run starts and stays as typed", async () => {
	const s = await session(record);
	assert.equal(await s.emit("input", { text: "yes, chain", source: "interactive" }), undefined);
	assert.deepEqual(JSON.parse(readFileSync(join(s.agentDir, "input.json"), "utf8")), { cwd: s.agentDir, sessionId: "s1", text: "yes, chain", source: "interactive" });
	assert.equal(s.log(), "");
});

for (const [name, script, timeoutMs] of [
	["missing", null],
	["slow", "sleep 5\n", 200],
	["crashing", "exit 3\n"],
	["killed", "kill -9 $$\n"],
	["unreadable", "echo '{'\n"],
	["not an object", "echo null\n"],
]) {
	test("a bushi that is " + name + " is logged, told once per session and stops nothing", async () => {
		const s = await session(script, { timeoutMs });
		await s.emit("input", { text: "a", source: "interactive" });
		await s.emit("input", { text: "b", source: "interactive" });
		assert.equal(s.notices.length, 1);
		assert.equal(s.notices[0][0], "warning");
		assert.match(s.log(), /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ input .+\n\S+ input .+\n$/);
		s.emit("session_start", { reason: "new" });
		assert.equal((await s.start()).result, undefined);
		assert.equal(s.notices.length, 2);
	});
}

test("a failing Pi context stops nothing either", async () => {
	const s = await session("exit 3\n");
	const broken = { get cwd() { throw new Error("stale"); } };
	const handlers = {};
	const { default: extension } = await import(pathToFileURL(join(s.agentDir, "bushi", "package", "index.ts")).href);
	extension({ on: (name, handler) => (handlers[name] = handler) });
	assert.equal(await handlers.input({ text: "a", source: "interactive" }, broken), undefined);
});
