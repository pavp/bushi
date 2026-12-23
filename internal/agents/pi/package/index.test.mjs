// Run by TestTheExtension in extension_test.go: the extension against a fake Pi and a fake bushi.
import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { chmodSync, copyFileSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, renameSync, rmSync, statSync, symlinkSync, writeFileSync } from "node:fs";
import { homedir, tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { pathToFileURL } from "node:url";

// fakeBushi runs the script of the session that calls it. It is one file for every test, since macOS takes a third
// of a second to start an executable for the first time.
const fakeBushi = join(mkdtempSync(join(tmpdir(), "bushi-fake-")), "bushi");
writeFileSync(fakeBushi, '#!/bin/sh\n. "$PI_CODING_AGENT_DIR/fake-bushi.sh"\n', { mode: 0o755 });

// session loads the extension from an agent directory whose bushi is the shell script given, null for none.
async function session(script, { timeoutMs = 5000, hasUI = true, tools = [], prefix = "set -e", agent } = {}) {
	const agentDir = realpathSync(mkdtempSync(join(tmpdir(), "bushi-pi-")));
	// Every test uses the same session id.
	for (const kept of ["bushi.modes", "bushi.permissions"]) globalThis[Symbol.for(kept)]?.clear();
	const pkg = join(agentDir, "bushi", "package");
	mkdirSync(pkg, { recursive: true });
	if (script !== null) writeFileSync(join(agentDir, "fake-bushi.sh"), script);
	for (const name of ["index.ts", "jobs.ts"]) copyFileSync(new URL("./" + name, import.meta.url), join(pkg, name));
	writeFileSync(join(pkg, "instructions.md"), "be careful\n");
	writeFileSync(join(pkg, "agents.json"), JSON.stringify({ "bushi-writer": { tools: ["read", "edit"], skills: true, prompt: "You write." } }));
	writeFileSync(join(pkg, "bushi.json"), JSON.stringify({ bin: script === null ? join(agentDir, "missing") : fakeBushi }));
	// Pi gives extensions its own module; this one says what each tool was created with.
	const lib = join(agentDir, "node_modules", "@earendil-works", "pi-coding-agent");
	mkdirSync(lib, { recursive: true });
	writeFileSync(join(lib, "package.json"), '{"type":"module","exports":"./index.js"}');
	writeFileSync(join(lib, "index.js"), 'export const VERSION = "1.11.0";\n' + ["Bash", "PowerShell", "Edit", "Write"]
		.map((name) => `export const create${name}ToolDefinition = (cwd, options) => ({ name: "${name.toLowerCase()}", cwd, options });\n`).join("") + `
		import { spawn } from "node:child_process";
		const shells = new Set();
		const killGroup = (pid) => {
			try {
				process.kill(-pid, "SIGKILL");
			} catch {}
		};
		// As Pi, which ends the shells before its extensions hear of the end.
		for (const signal of ["SIGTERM", "SIGHUP"]) process.on(signal, () => shells.forEach(killGroup));
		export const createLocalBashOperations = ({ shellPath }) => ({ exec: (command, cwd, { onData, signal }) => new Promise((resolve, reject) => {
			const child = spawn("/bin/sh", ["-c", command], { cwd, detached: true, env: { ...process.env, SHELL_PATH: shellPath } });
			shells.add(child.pid);
			child.on("exit", () => shells.delete(child.pid));
			child.stdout.on("data", onData);
			child.stderr.on("data", onData);
			signal.addEventListener("abort", () => killGroup(child.pid));
			// Pi goes by the shell's end, whoever still holds its output.
			child.on("exit", (exitCode) => setTimeout(() => (signal.aborted ? reject(new Error("aborted")) : resolve({ exitCode })), 100));
		}) });`);
	const handlers = {};
	const notices = [];
	const registered = [];
	const background = [];
	const followers = [];
	// follow calls bash_output or kill_shell and returns what the model reads.
	const follow = async (name, params) => (await followers.findLast((tool) => tool.name === name).execute("f", params, undefined, undefined, ctx)).content[0].text;
	const sent = [];
	const commands = {};
	const keys = {};
	const statuses = {};
	const pi = {
		registerShortcut: (key, options) => (keys[key] = options),
		registerCommand: (name, options) => (commands[name] = options),
		on: (name, handler) => (handlers[name] = handler),
		getSettings: () => ({ shellPath: "~/bin/zsh", shellCommandPrefix: prefix, compaction: { reserveTokens: 9 } }),
		getAllTools: () => tools.map(([name, source]) => ({ name, sourceInfo: { source } })),
		// With --tools, Pi activates every tool it allows again on each registration.
		registerTool: (tool) => (tool.name === "bash_background" ? background : ["bash_output", "kill_shell"].includes(tool.name) ? followers : registered).push(tool) && (active = [...tools.map(([name]) => name), ...[...background, ...followers].map((tool) => tool.name)]),
		sendMessage: (message, options) => sent.push([message, options]),
		getActiveTools: () => active,
		setActiveTools: (names) => (active = names),
	};
	let active = ["read"];
	// load is what Pi does on start and on reload: a new instance of the module takes over the events.
	let loads = 0;
	const load = async () => {
		const { default: extension, agentSpec } = await import(pathToFileURL(join(pkg, "index.ts")).href + "?" + loads++);
		if (agent) agentSpec(...agent).extension(pi);
		else extension(pi, timeoutMs);
	};
	await load();
	const ctx = { cwd: agentDir, mode: "tui", isIdle: () => true, hasUI, model: { provider: "p", id: "a/b" }, getContextUsage: () => ({ tokens: 7, contextWindow: 90, percent: 8 }), ui: { notify: (text, level) => notices.push([level, text]), setStatus: (key, text) => (statuses[key] = text) }, sessionManager: { getSessionId: () => "s1" } };
	const start = () => {
		const event = { systemPromptOptions: { sections: {} } };
		return Promise.resolve(handlers.before_agent_start(event, ctx)).then((result) => ({ event, result }));
	};
	return { handlers, commands, keys, press: (key) => keys[key]?.handler(ctx), statuses, command: (name, args = "") => commands[name]?.handler(args, ctx), background, follow, sent, ctx, agentDir, notices, registered, active: () => active, load, start, emit: (name, event) => handlers[name]?.(event, ctx), log: () => (existsSync(join(agentDir, "bushi", "hook.log")) ? readFileSync(join(agentDir, "bushi", "hook.log"), "utf8") : "") };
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

test("a reload before the first run still delivers the session start, and one after it does not", async () => {
	const s = await session(`case "$(cat)" in *resume*) echo '{"context":"the task"}';; esac\n`);
	const reload = async () => {
		await s.load();
		s.emit("session_start", { reason: "reload" });
	};
	s.emit("session_start", { reason: "resume" });
	await reload();
	await reload();
	assert.equal((await s.start()).result?.message.content, "the task");
	await reload();
	assert.equal((await s.start()).result, undefined);
});

test("a process out of file descriptors goes on", async () => {
	const s = await session("exit 0\n");
	const script = `
		import { openSync } from "node:fs";
		const { default: extension } = await import(${JSON.stringify(pathToFileURL(join(s.agentDir, "bushi", "package", "index.ts")).href)});
		const handlers = {};
		extension({ on: (name, handler) => (handlers[name] = handler), registerCommand: () => {}, registerShortcut: () => {} }, 200);
		const ctx = { cwd: "/", ui: { notify: (text, level) => process.stdout.write(level) }, sessionManager: { getSessionId: () => "s1" } };
		process.stdout.write("full:");
		try { for (;;) openSync("/dev/null"); } catch (error) { if (error.code !== "EMFILE") throw error; }
		await handlers.input({ text: "a", source: "interactive" }, ctx);
		await new Promise((resolve) => setTimeout(resolve, 400));
	`;
	const run = spawnSync("sh", ["-c", 'ulimit -n 128 && exec "$0" --input-type=module -e "$1"', process.execPath, script], { encoding: "utf8" });
	assert.deepEqual([run.status, run.stdout], [0, "full:warning"], run.stderr);
});

test("what the user types is relayed before the run starts and stays as typed", async () => {
	const s = await session(record);
	assert.equal(await s.emit("input", { text: "yes, chain", source: "interactive" }), undefined);
	assert.deepEqual(JSON.parse(readFileSync(join(s.agentDir, "input.json"), "utf8")), { cwd: s.agentDir, sessionId: "s1", text: "yes, chain", source: "interactive" });
	assert.equal(s.log(), "");
});

const call = (toolName, toolCallId, input, parentToolCallId) => ({ toolName, toolCallId, input, parentToolCallId });
const result = (event, text, rest = {}) => ({ ...event, content: [{ type: "text", text }], isError: false, ...rest });

test("a call bushi refuses is blocked with its reason, and any other call runs", async () => {
	const s = await session(record + 'grep -q force "$PI_CODING_AGENT_DIR/tool-call.json" && echo \'{"block":true,"reason":"no force push","context":"see the plan"}\'\nexit 0\n');
	assert.deepEqual(await s.emit("tool_call", call("bash", "c1", { command: "git push --force" })), { block: true, reason: "no force push\nsee the plan" });
	assert.deepEqual(JSON.parse(readFileSync(join(s.agentDir, "tool-call.json"), "utf8")), {
		cwd: s.agentDir, sessionId: "s1", piVersion: "1.11.0", toolName: "bash", toolCallId: "c1", input: { command: "git push --force" }, isError: false, mode: "tui", runningJobs: 0, screen: true, sessionRules: [],
	});
	assert.equal(await s.emit("tool_call", call("edit", "c2", { path: "a.go" })), undefined);
});

// asking is a session whose bushi asks about every call; choose answers each question with one of its options.
async function asking(reply, choose, options) {
	const s = await session(record + `[ "$4" = tool-call ] && printf '%s' '${JSON.stringify(reply)}'\nexit 0\n`, options);
	s.questions = [];
	s.ctx.ui.select = async (title, choices, opts) => {
		s.questions.push([title, choices, opts]);
		return choose(choices, s.questions.length);
	};
	s.call = (id, toolName = "bash") => s.emit("tool_call", { toolName, toolCallId: id, input: { command: "x" } });
	s.relayed = () => JSON.parse(readFileSync(join(s.agentDir, "tool-call.json"), "utf8"));
	return s;
}
const question = { block: true, reason: "refused", ask: "Run it?", rule: "Bash(x)" };

test("a call bushi asks about runs once, for the session or not, as the user answers", async () => {
	const answers = [(c) => c[0], (c) => c[2], () => undefined, (c) => c[1], (c) => c[2]];
	const s = await asking(question, (choices, n) => answers[n - 1](choices));
	assert.equal(await s.call("1"), undefined);
	assert.deepEqual(s.relayed().sessionRules, []);
	assert.equal(s.relayed().screen, true);
	assert.deepEqual(s.questions[0].slice(0, 2), ["Run it?", ["Yes", "Yes, and do not ask again in this session: Bash(x)", "No"]]);
	assert.equal(s.questions[0][2].blockedKind, "permission");
	assert.deepEqual(await s.call("2"), { block: true, reason: "refused" });
	assert.deepEqual(await s.call("3"), { block: true, reason: "refused" });
	assert.equal(await s.call("4"), undefined);
	// Answered for the session, it is not asked again, after a reload either; the next session starts without rules.
	assert.equal(await s.call("5"), undefined);
	await s.emit("session_shutdown", { reason: "reload" });
	await s.load();
	assert.equal(await s.call("6"), undefined);
	assert.deepEqual(s.relayed().sessionRules, ["Bash(x)"]);
	assert.equal(s.questions.length, 4);
	await s.emit("session_shutdown", { reason: "quit" });
	assert.deepEqual(await s.call("7"), { block: true, reason: "refused" });
	assert.equal(s.questions.length, 5);
});

test("an answer for the session may add several rules, and a later question is skipped only when all of them are there", async () => {
	const s = await asking({ ...question, rule: "Bash(a *)\nBash(b *)" }, (choices, n) => choices[n === 1 ? 1 : 2]);
	assert.equal(await s.call("1"), undefined);
	assert.equal(s.questions[0][1][1], "Yes, and do not ask again in this session: Bash(a *) and Bash(b *)");
	assert.equal(await s.call("2"), undefined);
	assert.deepEqual(s.relayed().sessionRules, ["Bash(a *)", "Bash(b *)"]);
	assert.equal(s.questions.length, 1);
	writeFileSync(join(s.agentDir, "fake-bushi.sh"), `printf '%s' '${JSON.stringify({ ...question, rule: "Bash(a *)\nBash(c *)" })}'\n`);
	assert.deepEqual(await s.call("3"), { block: true, reason: "refused" });
});

test("a call bushi could not check is asked in a mode that asks, and refused in dontAsk", async () => {
	for (const [defaultMode, questions, runs] of [["default", 1, true], ["acceptEdits", 1, true], ["plan", 1, true], ["dontAsk", 0, false], ["bypassPermissions", 0, true]]) {
		const s = await asking({}, (choices) => choices[0]);
		writeFileSync(join(s.agentDir, "fake-bushi.sh"), "exit 3\n");
		writeFileSync(join(s.agentDir, "bushi", "permissions.json"), JSON.stringify({ permissions: { defaultMode, ask: null, deny: [] } }));
		assert.equal((await s.call("1")) === undefined, runs, defaultMode);
		assert.equal(s.questions.length, questions, defaultMode);
	}
});

test("a question without a rule offers no answer for the session, and a dialog that fails refuses", async () => {
	const s = await asking({ ...question, rule: undefined }, (choices, n) => {
		if (n === 2) throw new Error("closed");
		return choices[0];
	});
	assert.equal(await s.call("1"), undefined);
	assert.deepEqual(s.questions[0][1], ["Yes", "No"]);
	assert.deepEqual(await s.call("2"), { block: true, reason: "refused" });
	assert.equal(await s.call("3"), undefined);
});

test("calls that overlap ask one at a time, and one the user stopped meanwhile is refused unasked", async () => {
	const open = [];
	const s = await asking(question, () => new Promise((resolve) => open.push(resolve)));
	const until = async (n) => {
		for (let i = 0; open.length < n; i++) {
			assert.ok(i < 1000, "no question opened");
			await new Promise((resolve) => setTimeout(resolve, 5));
		}
	};
	const first = s.call("1");
	await until(1);
	const second = s.call("2");
	const stop = new AbortController();
	s.ctx.signal = stop.signal;
	const third = s.call("3");
	await new Promise((resolve) => setTimeout(resolve, 300));
	assert.equal(open.length, 1);
	stop.abort();
	open[0]("No");
	assert.deepEqual(await first, { block: true, reason: "refused" });
	await until(2);
	open[1]("Yes");
	assert.equal(await second, undefined);
	assert.deepEqual(await third, { block: true, reason: "refused" });
	assert.equal(open.length, 2);
});

test("a call bushi could not check is asked where the user has ask rules, refused without a screen, and runs elsewhere", async () => {
	for (const [asks, hasUI, answer, runs] of [[true, true, 0, true], [true, true, 1, false], [true, false, 0, false], [false, true, 1, true], [undefined, true, 1, true]]) {
		const s = await asking({}, (choices) => choices[answer], { hasUI });
		writeFileSync(join(s.agentDir, "fake-bushi.sh"), "exit 3\n");
		if (asks !== undefined) writeFileSync(join(s.agentDir, "bushi", "permissions.json"), JSON.stringify({ permissions: { ask: asks ? ["Edit"] : [], deny: [] } }));
		const result = await s.emit("tool_call", { toolName: "bash", toolCallId: "1", input: { command: "rm \u202e\u3164\u2800\u00a0 x" } });
		assert.equal(result === undefined, runs, JSON.stringify([asks, hasUI, answer, result]));
		assert.equal(s.questions.length, asks && hasUI ? 1 : 0);
		if (asks && hasUI) assert.match(s.questions[0][0], /could not check[^]*bash[^]*rm \\u202e\\u3164\\u2800\\u00a0 x/);
		if (!runs) assert.match(result.reason, /could not check/);
	}
});

test("what bushi says of a call is added to its result, structured content kept", async () => {
	const s = await session('case "$4" in tool-call) echo \'{"context":"before"}\';; tool-result) echo \'{"context":"after","notice":"look"}\';; esac\n');
	const write = call("write", "c1", { path: "a.md" });
	assert.equal(await s.emit("tool_call", write), undefined);
	const texts = ["done", "before", "after"].map((text) => ({ type: "text", text }));
	assert.deepEqual(await s.emit("tool_result", result(write, "done", { structuredContent: { ok: 1 } })), { content: texts, structuredContent: { ok: 1 } });
	assert.deepEqual(await s.emit("tool_result", result(call("bash", "c2", { command: "ls" }), "done")), { content: [texts[0], texts[2]] });
	assert.deepEqual(s.notices, [["info", "look"], ["info", "look"]]);
});

test("what bushi says of nested calls arrives on the outermost call's result, failed or not", async () => {
	const s = await session('case "$4" in tool-call) echo \'{"context":"before"}\';; tool-result) echo \'{"context":"after"}\';; esac\n');
	for (const id of ["p/1/1", "p/1/2"]) {
		const nested = call("edit", id, { path: "a.md" }, "p/1");
		await s.emit("tool_call", nested);
		assert.equal(await s.emit("tool_result", result(nested, "done")), undefined);
	}
	assert.equal(await s.emit("tool_result", result(call("codemode", "p/1", {}, "p"), "done")), undefined);
	const parent = result(call("codemode", "p", {}), "script failed", { isError: true });
	assert.deepEqual((await s.emit("tool_result", parent)).content.map((part) => part.text), ["script failed", "before", "after"]);
	assert.equal(await s.emit("tool_result", parent), undefined);
});

test("Pi's own checked tools run one at a time, each call checked after the one before it ran", async () => {
	const s = await session("exit 0\n", { tools: [["read", "builtin"], ["bash", "builtin"], ["edit", "builtin"], ["powershell", "builtin"], ["write", "npm:other"]] });
	s.emit("session_start", { reason: "startup" });
	assert.deepEqual(s.registered, []);
	await s.start();
	const shell = { shellPath: join(homedir(), "bin/zsh"), commandPrefix: "set -e" };
	const one = (name, options) => ({ name, cwd: s.agentDir, options, executionMode: "sequential" });
	assert.deepEqual(s.registered.sort((a, b) => (a.name < b.name ? -1 : 1)), [one("bash", shell), one("edit", undefined), one("powershell", undefined)]);
	assert.deepEqual([s.log(), s.active()], ["", ["read", "bash_background", "bash_output", "kill_shell"]]);
	assert.deepEqual(s.notices, [["warning", "Another extension provides Pi's write tool: Bushi checks each call to it, but calls sent together are checked before any of them runs"]]);
});

test("Pi's own tools raise no warning, and a later session in the same process keeps them in order", async () => {
	const tools = [["bash", "builtin"], ["edit", "builtin"]];
	const s = await session("exit 0\n", { tools });
	s.emit("session_start", { reason: "startup" });
	await s.start();
	for (const tool of tools) tool[1] = "local";
	await s.start();
	assert.equal(s.registered.length, 2);
	s.emit("session_start", { reason: "new" });
	await s.start();
	assert.deepEqual(s.registered.map((tool) => tool.name), ["bash", "edit", "bash", "edit"]);
	assert.deepEqual(s.notices, []);
});

test("a tool another extension provides as the session starts is left as it is", async () => {
	const tools = [["bash", "builtin"]];
	const s = await session("exit 0\n", { tools });
	s.emit("session_start", { reason: "startup" });
	tools[0][1] = "npm:other";
	await s.start();
	assert.deepEqual([s.registered, s.notices.length], [[], 1]);
});

test("a Pi whose tools cannot be put in order opens, and the user is told what is missing", async () => {
	const tools = [];
	const s = await session("exit 0\n", { tools });
	s.emit("session_start", { reason: "startup" });
	tools.map = null;
	await s.start();
	assert.match(s.log(), /^\S+ tool-order .+\n$/);
	assert.deepEqual(s.notices, [["warning", "Bushi could not put Pi's tools in order: it checks each call, but calls sent together are checked before any of them runs; run bushi doctor --runtime pi"]]);
});

test("a result waits for the calls its script left running, and a later call never gets their text", async () => {
	const s = await session('[ "$4" = tool-result ] && sleep 0.3 && echo \'{"context":"after"}\'\nexit 0\n');
	const nested = call("write", "p/1", { path: "a.md" }, "p");
	const parent = call("codemode", "p", {});
	const run = async () => {
		await s.emit("tool_result", result(nested, "done"));
		s.emit("tool_execution_end", nested);
	};
	s.emit("tool_execution_start", nested);
	const began = Date.now();
	const late = run();
	assert.deepEqual((await s.emit("tool_result", result(parent, "script"))).content.map((part) => part.text), ["script", "after"]);
	assert.ok(Date.now() - began < 3000, "the result waited for the timeout");
	await late;
	await run();
	await s.emit("tool_call", parent);
	assert.equal(await s.emit("tool_result", result(parent, "script")), undefined);
});

test("a call that never ends holds its parent's result no longer than the timeout", async () => {
	const s = await session("exit 0\n", { timeoutMs: 200 });
	s.emit("tool_execution_start", call("bash", "p/1", { command: "sleep 9" }, "p"));
	assert.equal(await s.emit("tool_result", result(call("codemode", "p", {}), "script")), undefined);
});

test("every call is relayed, since a rule may name any tool, and a notice about them comes once per session", async () => {
	const s = await session(record + `[ "$4" = tool-call ] && echo '{"block":true,"reason":"no","notice":"look"}'\nexit 0\n`);
	for (const tool of ["read", "mcp__a__b"]) {
		assert.deepEqual(await s.emit("tool_call", call(tool, "c1", { path: "a.go" })), { block: true, reason: "no" });
		assert.equal(JSON.parse(readFileSync(join(s.agentDir, "tool-call.json"), "utf8")).toolName, tool);
	}
	assert.deepEqual(s.notices, [["info", "look"]]);
	s.emit("session_start", { reason: "new" });
	await s.start();
	await s.emit("tool_call", call("read", "c2", { path: "a.go" }));
	assert.equal(s.notices.length, 2);
});

test("the result of a call bushi's guards do not follow, or that failed, is not relayed", async () => {
	const s = await session(record);
	assert.equal(await s.emit("tool_result", result(call("read", "c1", { path: "a.go" }), "text")), undefined);
	assert.equal(await s.emit("tool_result", result(call("bash", "c2", { command: "false" }), "", { isError: true })), undefined);
	assert.ok(!existsSync(join(s.agentDir, "tool-result.json")));
});

const settle = (contextMessages, rest = {}) => ({ outcome: "completed", entries: [], continue: false, context: { contextMessages }, ...rest });
const says = (...texts) => ({ role: "assistant", content: texts.map((text) => ({ type: "text", text })) });

test("a run bushi sends on goes on once, and the next run is checked again", async () => {
	const s = await session(record + `[ "$4" = before-settle ] && echo '{"context":"declare it","notice":"look"}'\nexit 0\n`);
	await s.start();
	const other = { type: "custom", customType: "other" };
	const ends = () => s.emit("agent_before_settle", settle([says("first"), { role: "user", content: "go on" }, { role: "assistant", content: [{ type: "thinking", thinking: "hm" }, ...says("Done.", "Risk: none").content] }, { role: "custom", content: "x" }], { entries: [other] }));
	const goesOn = { entries: [other, { type: "custom_message", customType: "bushi", content: "declare it", display: false }], continue: true };
	assert.deepEqual(await ends(), goesOn);
	assert.deepEqual(JSON.parse(readFileSync(join(s.agentDir, "before-settle.json"), "utf8")), { cwd: s.agentDir, sessionId: "s1", outcome: "completed", lastMessage: "Done.\nRisk: none" });
	assert.equal(await ends(), undefined);
	assert.deepEqual(s.notices, [["info", "look"]]);
	await s.start();
	assert.deepEqual(await ends(), goesOn);
});

test("a run bushi has nothing to ask of ends, whatever it tells the user", async () => {
	const s = await session(`[ "$4" = before-settle ] && echo '{"notice":"the plan waits"}'\nexit 0\n`);
	assert.equal(await s.emit("agent_before_settle", settle([])), undefined);
	assert.deepEqual([s.notices, s.log()], [[["info", "the plan waits"]], ""]);
});

const turn = (toolResults, rest = {}) => ({ outcome: "completed", entries: [], continue: false, toolResults, ...rest });
const note = (content) => ({ type: "custom_message", customType: "bushi", content, display: false });

test("a turn with tool results tells bushi Pi's usage and compaction settings, and its answer reaches the model", async () => {
	const s = await session(record + `[ "$4" = turn-end ] && echo '{"context":"zone high","notice":"zone high"}'\nexit 0\n`);
	assert.equal(await s.emit("turn_end", turn([])), undefined);
	assert.ok(!existsSync(join(s.agentDir, "turn-end.json")));
	const other = { type: "custom", customType: "other" };
	assert.deepEqual(await s.emit("turn_end", turn([{}], { entries: [other] })), { entries: [other, note("zone high")] });
	assert.deepEqual(JSON.parse(readFileSync(join(s.agentDir, "turn-end.json"), "utf8")), {
		cwd: s.agentDir, sessionId: "s1", usage: { tokens: 7, contextWindow: 90, percent: 8 }, compaction: { reserveTokens: 9 }, model: "p/a/b",
	});
	assert.deepEqual(s.notices, [["info", "zone high"]]);
});

test("what bushi says of a prompt reaches the model with it, or in the turn that is running", async () => {
	const s = await session(`case "$4" in session-start) echo '{"context":"the task"}';; input) echo '{"context":"zone normal"}';; esac\n`);
	const prompt = () => s.emit("input", { text: "a", source: "interactive" });
	s.emit("session_start", { reason: "startup" });
	await prompt();
	assert.equal((await s.start()).result.message.content, "the task\nzone normal");
	assert.equal((await s.start()).result, undefined);
	await prompt();
	assert.deepEqual(await s.emit("turn_end", turn([{}])), { entries: [note("zone normal")] });
	assert.equal(await s.emit("turn_end", turn([{}])), undefined);
	await prompt();
	s.emit("session_start", { reason: "new" });
	assert.equal((await s.start()).result.message.content, "the task");
});

test("after a compaction the task reaches the model before its next answer, whenever Pi compacts", async () => {
	const s = await session(record + `[ "$4" = compacted ] && echo '{"context":"go on from T1"}'\nexit 0\n`);
	const compacts = (reason) => s.emit("session_compact", { reason, willRetry: false });
	const text = { customType: "bushi", content: "go on from T1", display: false };
	await compacts("manual");
	assert.deepEqual(s.sent.splice(0), [[text, { triggerTurn: false }]]);
	assert.deepEqual(JSON.parse(readFileSync(join(s.agentDir, "compacted.json"), "utf8")), { cwd: s.agentDir, sessionId: "s1" });
	// Before a run starts.
	await compacts("threshold");
	assert.deepEqual((await s.start()).result.message, text);
	s.emit("agent_start", {});
	// Between two answers of a run.
	await compacts("threshold");
	assert.deepEqual(s.sent.splice(0), [[text, { deliverAs: "steer" }]]);
	// After the answer that filled the context, which Pi then asks for again.
	s.emit("agent_end", {});
	await compacts("overflow");
	assert.deepEqual(s.sent, []);
	s.emit("agent_start", {});
	assert.deepEqual(s.sent.splice(0), [[text, { deliverAs: "steer" }]]);
	s.emit("agent_end", {});
	s.emit("agent_start", {});
	assert.deepEqual(s.sent, []);
});

test("/bushi:context shows the user what bushi reports, with the commands that still run", async () => {
	const s = await session(record + `[ "$4" = context ] && echo '{"notice":"the report"}'\nexit 0\n`);
	s.emit("session_start", { reason: "startup" });
	const id = jobId(await inBackground(s, "c1", "sleep 30\necho two"));
	const over = jobId(await inBackground(s, "c2", "true"));
	await until("end", async () => /exit code 0/.test(await s.follow("bash_output", { id: over })));
	const sent = s.sent.length;
	await s.command("bushi:context");
	assert.deepEqual(JSON.parse(readFileSync(join(s.agentDir, "context.json"), "utf8")), {
		cwd: s.agentDir, sessionId: "s1", usage: { tokens: 7, contextWindow: 90, percent: 8 }, compaction: { reserveTokens: 9 }, model: "p/a/b", jobs: [id + ": sleep 30 ..."],
	});
	assert.deepEqual(s.notices, [["info", "the report"]]);
	assert.equal(s.sent.length, sent);
	await s.emit("session_shutdown", {});
});

test("/bushi:autocompact passes the size on and reloads when bushi says so, its notice shown by the reloaded extension", async () => {
	const s = await session(record + `[ "$4" = autocompact ] && cat "$PI_CODING_AGENT_DIR/reply.json"\nexit 0\n`);
	const answers = (reply) => writeFileSync(join(s.agentDir, "reply.json"), JSON.stringify(reply));
	const asked = [];
	let yes = true;
	let reloads = 0;
	s.ctx.ui.confirm = async (title, text) => asked.push([title, text]) && yes;
	s.ctx.reload = async () => {
		reloads++;
		await s.load();
		await s.emit("session_start", { reason: "reload" });
		s.ctx.ui.notify("Reloaded", "info"); // Pi's own, which takes the place of a notice just before it.
	};
	s.ctx.isIdle = () => false;
	answers({ notice: "saved" });
	await s.command("bushi:autocompact", "150k");
	assert.deepEqual(JSON.parse(readFileSync(join(s.agentDir, "autocompact.json"), "utf8")), {
		cwd: s.agentDir, sessionId: "s1", usage: { tokens: 7, contextWindow: 90, percent: 8 }, compaction: { reserveTokens: 9 }, model: "p/a/b", size: "150k", idle: false, runningJobs: 0,
	});
	assert.deepEqual([s.notices.splice(0), reloads], [[["info", "saved"]], 0]);

	const reply = { notice: "now", later: "at the next reload", reload: true };
	answers(reply);
	await s.command("bushi:autocompact", "150k");
	assert.deepEqual([s.notices.splice(0), reloads, asked.length], [[["info", "Reloaded"], ["info", "now"]], 1, 0]);

	answers({ ...reply, confirm: "stops 1 command" });
	await s.command("bushi:autocompact", "150k");
	assert.deepEqual([s.notices.splice(0), reloads, asked.splice(0)], [[["info", "Reloaded"], ["info", "now"]], 2, [["Reload Pi now?", "stops 1 command"]]]);
	yes = false;
	await s.command("bushi:autocompact", "150k");
	assert.deepEqual([s.notices.splice(0), reloads, asked.splice(0).length], [[["info", "at the next reload"]], 2, 1]);
	s.ctx.hasUI = false;
	await s.command("bushi:autocompact", "150k");
	assert.deepEqual([s.notices.splice(0), reloads, asked.length], [[["info", "at the next reload"]], 2, 0]);

	// Pi refuses to reload when a run started meanwhile: by a warning in its interface, by an error elsewhere.
	answers(reply);
	for (const refuses of [async () => {}, async () => { throw new Error("streaming"); }]) {
		s.ctx.reload = refuses;
		await s.command("bushi:autocompact", "150k");
		assert.deepEqual(s.notices.splice(0), [["info", "at the next reload"]]);
	}
	await s.emit("session_start", { reason: "reload" });
	assert.deepEqual(s.notices, []);
});

test("a Pi that cannot tell its usage stops nothing", async () => {
	const s = await session("exit 0\n");
	s.ctx.getContextUsage = () => { throw new Error("stale"); };
	assert.equal(await s.emit("turn_end", turn([{}])), undefined);
	assert.match(s.log(), /^\S+ turn-end Error: stale\n$/);
});

for (const [name, script, timeoutMs] of [
	["missing", null],
	["slow", "sleep 5\n", 200],
	["crashing", "exit 3\n"],
	["killed", "kill -9 $$\n"],
	["unreadable", "echo '{'\n"],
	["not an object", "echo null\n"],
	["a bare number", "echo 7\n"],
	["answering no text", "echo '{\"context\":{\"a\":1}}'\n"],
]) {
	test("a bushi that is " + name + " is logged, told once per session and stops nothing", async () => {
		const s = await session(script, { timeoutMs });
		await s.emit("input", { text: "a", source: "interactive" });
		await s.emit("input", { text: "b", source: "interactive" });
		assert.equal(await s.emit("tool_call", call("bash", "c1", { command: "ls" })), undefined);
		assert.equal(await s.emit("tool_result", result(call("bash", "c1", { command: "ls" }), "done")), undefined);
		assert.equal(await s.emit("agent_before_settle", settle([says("done")])), undefined);
		assert.equal(s.notices.length, 1);
		assert.equal(s.notices[0][0], "warning");
		assert.match(s.log(), /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ input .+\n\S+ input .+\n\S+ tool-call .+\n\S+ tool-result .+\n\S+ before-settle .+\n$/);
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
	extension({ registerCommand: () => {}, registerShortcut: () => {}, on: (name, handler) => (handlers[name] = handler) });
	assert.equal(await handlers.input({ text: "a", source: "interactive" }, broken), undefined);
});

// until waits for what a background command does on its own.
async function until(what, check) {
	for (const began = Date.now(); !(await check()); await new Promise((resolve) => setTimeout(resolve, 20))) assert.ok(Date.now() - began < 5000, "no " + what);
}

const alive = (pid) => {
	try {
		return process.kill(pid, 0);
	} catch {
		return false;
	}
};

// inBackground runs a command as Pi does once its call was checked, and returns its log's path.
async function inBackground(s, id, command) {
	const event = call("bash_background", id, { command });
	assert.equal(await s.emit("tool_call", event), undefined);
	const { content } = await s.background[0].execute(id, { command }, undefined, undefined, s.ctx);
	s.emit("tool_execution_end", event);
	return content[0].text.match(/\/\S+\.log/)[0];
}

const runningJobs = (s) => JSON.parse(readFileSync(join(s.agentDir, "tool-call.json"), "utf8")).runningJobs;

test("a background command answers at once and writes to a private log until the session ends, which stops all it started", async () => {
	const s = await session(record);
	s.emit("session_start", { reason: "startup" });
	assert.deepEqual(s.background.map((tool) => tool.executionMode), ["sequential"]);
	const first = await inBackground(s, "c1", 'echo "$SHELL_PATH $-"; echo oops >&2; sleep 60 & echo "pid $!"; wait');
	const second = await inBackground(s, "c2", "sleep 60");
	assert.notEqual(first, second);
	await until("output", () => /pid \d+\n/.test(readFileSync(first, "utf8")));
	const [shell, ...rest] = readFileSync(first, "utf8").split("\n");
	assert.match(shell, new RegExp("^" + join(homedir(), "bin/zsh") + " .*e"));
	assert.ok(rest.includes("oops"));
	assert.deepEqual([statSync(join(first, "..")).mode & 0o777, statSync(first).mode & 0o777], [0o700, 0o600]);
	const pid = Number(readFileSync(first, "utf8").match(/pid (\d+)/)[1]);
	assert.ok(alive(pid));
	await s.emit("session_shutdown", { reason: "quit" });
	await until("end of the process the command started", () => !alive(pid));
	assert.ok(!existsSync(join(first, "..")));
	await s.emit("session_shutdown", { reason: "quit" });
});

test("the end of a session also stops what a background command put in a process group of its own", async () => {
	const s = await session("exit 0\n");
	s.emit("session_start", { reason: "startup" });
	const log = await inBackground(s, "c1", 'set -m; sh -c \'echo "pid $$"; sleep 60; echo late\' & wait');
	await until("output", () => /pid \d+\n/.test(readFileSync(log, "utf8")));
	const pid = Number(readFileSync(log, "utf8").match(/pid (\d+)/)[1]);
	await s.emit("session_shutdown", { reason: "quit" });
	await until("end of the process group", () => !alive(pid) && !alive(-pid));
});

for (const signal of ["SIGTERM", "SIGHUP"]) {
	test("a " + signal + " also stops what a background command put in a process group of its own", async () => {
		const s = await session("exit 0\n");
		s.emit("session_start", { reason: "startup" });
		const before = process.listenerCount(signal);
		const log = await inBackground(s, "c1", 'set -m; sh -c \'echo "pid $$"; sleep 60; echo late\' & wait');
		await until("output", () => /pid \d+\n/.test(readFileSync(log, "utf8")));
		const pid = Number(readFileSync(log, "utf8").match(/pid (\d+)/)[1]);
		process.emit(signal);
		await new Promise((resolve) => setTimeout(resolve, 200));
		await s.emit("session_shutdown", { reason: "quit" });
		await until("end of the process group", () => !alive(pid) && !alive(-pid));
		assert.equal(process.listenerCount(signal), before);
	});
}

test("what a background command leaves running counts and stops with the session, whatever the user's prefix traps", async () => {
	const s = await session(record, { prefix: "trap 'echo bye' EXIT" });
	s.emit("session_start", { reason: "startup" });
	const log = await inBackground(s, "c1", 'sleep 60 & echo "pid $!"');
	await until("output", () => /pid \d+\n/.test(readFileSync(log, "utf8")));
	const pid = Number(readFileSync(log, "utf8").match(/pid (\d+)/)[1]);
	await new Promise((resolve) => setTimeout(resolve, 300));
	await s.emit("tool_call", call("bash", "c2", { command: "ls" }));
	assert.equal(runningJobs(s), 1);
	await s.emit("session_shutdown", { reason: "quit" });
	await until("end of the process the command left", () => !alive(pid));
});

test("a background command starts after something else removed the logs", async () => {
	const s = await session("exit 0\n");
	s.emit("session_start", { reason: "startup" });
	rmSync(join(await inBackground(s, "c1", "sleep 60"), ".."), { recursive: true, maxRetries: 5 }); // The job may still be writing there.
	const log = await inBackground(s, "c2", "echo ready");
	await until("output", () => readFileSync(log, "utf8") === "ready\n");
	await s.emit("session_shutdown", { reason: "quit" });
	assert.ok(!existsSync(join(log, "..")));
});

test("bushi hears how many background commands run, those it let pass and have not started included", async () => {
	const s = await session(record + 'grep -q refused "$PI_CODING_AGENT_DIR/tool-call.json" && echo \'{"block":true,"reason":"no"}\'\nexit 0\n');
	s.emit("session_start", { reason: "startup" });
	const passed = call("bash_background", "c1", { command: "a" });
	await s.emit("tool_call", passed);
	assert.equal(runningJobs(s), 0);
	await s.emit("tool_call", call("bash_background", "c2", { command: "refused" }));
	assert.equal(runningJobs(s), 1);
	await s.emit("tool_call", call("bash", "c3", { command: "ls" }));
	assert.equal(runningJobs(s), 1);
	s.emit("tool_execution_end", passed);
	await inBackground(s, "c4", "sleep 60");
	const log = await inBackground(s, "c5", "echo done");
	assert.equal(runningJobs(s), 1);
	await until("output", () => readFileSync(log, "utf8") === "done\n");
	await new Promise((resolve) => setTimeout(resolve, 100));
	await s.emit("tool_call", call("bash", "c6", { command: "ls" }));
	assert.equal(runningJobs(s), 1);
	await s.emit("session_shutdown", { reason: "new" });
	await s.emit("tool_call", call("bash", "c7", { command: "ls" }));
	assert.equal(runningJobs(s), 0);
});

test("a background tool another extension provides is left as it is, and Bushi's own raises no warning", async () => {
	const other = await session("exit 0\n", { tools: [["bash_background", "npm:other"]] });
	other.emit("session_start", { reason: "startup" });
	await other.start();
	assert.deepEqual([other.background.length, other.notices.length], [0, 1]);
	const tools = [];
	const own = await session("exit 0\n", { tools });
	own.emit("session_start", { reason: "startup" });
	tools.push(["bash_background", "local"]);
	await own.start();
	own.emit("session_start", { reason: "new" });
	assert.deepEqual([own.background.length, own.notices], [1, []]);
});

test("a Pi that takes no background tool opens, and the user is told", async () => {
	const s = await session("exit 0\n", { tools: null });
	s.emit("session_start", { reason: "startup" });
	assert.match(s.log(), /^\S+ background-tool .+\n$/);
	assert.deepEqual(s.notices, [["warning", "Bushi could not add its tools for background commands; run bushi doctor --runtime pi"]]);
});

test("a pid file that is missing, empty or broken names no process to stop", async () => {
	const s = await session("exit 0\n");
	const { processes } = await import(pathToFileURL(join(s.agentDir, "bushi", "package", "jobs.ts")).href);
	const files = ["", "0\n", "1\n", "-1\n", "x\n"].map((text, i) => {
		const file = join(s.agentDir, i + ".pid");
		writeFileSync(file, text);
		return file;
	});
	// A pid used again by a program this process did not start names none either.
	writeFileSync(join(s.agentDir, "reused.pid"), process.pid + "\n");
	assert.deepEqual(processes([...files, join(s.agentDir, "missing.pid"), join(s.agentDir, "reused.pid")]), []);
	const child = spawn("sleep", ["60"]);
	writeFileSync(files[0], child.pid + "\n");
	assert.deepEqual(processes(files), [child.pid]);
	child.kill();
});

const jobId = (log) => log.match(/job_[0-9a-f]+/)[0];

test("the end of a background command is told once, with its exit code, last lines and log, and starts a turn", async () => {
	const s = await session("exit 0\n");
	s.emit("session_start", { reason: "startup" });
	const log = await inBackground(s, "c1", "seq 1 30; echo oops >&2; exit 3");
	await until("notice", () => s.sent.length > 0);
	const [{ customType, content, display }, options] = s.sent[0];
	assert.deepEqual([customType, display, options], ["bushi", true, { deliverAs: "steer", triggerTurn: true }]);
	assert.ok(content.startsWith(jobId(log) + " ended with exit code 3"), content);
	assert.ok(content.includes("seq 1 30") && content.includes(log) && content.endsWith("\n29\n30\noops"), content);
	assert.doesNotMatch(content, /^10$/m);
	const later = await s.follow("bash_output", { id: jobId(log), lines: 2 });
	assert.ok(later.includes("ended with exit code 3") && later.endsWith("\n30\noops") && !later.includes("\n29\n"), later);
	await s.emit("session_shutdown", { reason: "quit" });
	assert.equal(s.sent.length, 1);
});

test("a running background command is read without waiting, and one the agent stops ends with its processes and no notice", async () => {
	const s = await session(record);
	s.emit("session_start", { reason: "startup" });
	const other = await inBackground(s, "c0", "sleep 60");
	const log = await inBackground(s, "c1", 'set -m; sh -c \'echo "pid $$"; sleep 60; echo late\' & wait');
	await until("output", () => /pid \d+\n/.test(readFileSync(log, "utf8")));
	const text = await s.follow("bash_output", { id: jobId(log) });
	assert.match(text, /^job_\w+ is running/);
	const pid = Number(text.match(/pid (\d+)$/)[1]);
	assert.match(await s.follow("bash_output", { id: jobId(other) }), /is running[^]*no output/);
	assert.match(await s.follow("kill_shell", { id: jobId(log) }), /^job_\w+ was stopped/);
	await until("end of the process group", () => !alive(pid) && !alive(-pid));
	assert.match(await s.follow("bash_output", { id: jobId(log) }), /^job_\w+ was stopped/);
	assert.match(await s.follow("kill_shell", { id: jobId(log) }), /^job_\w+ had already ended/);
	await s.emit("tool_call", call("bash", "c2", { command: "ls" }));
	assert.equal(runningJobs(s), 1);
	await s.emit("session_shutdown", { reason: "quit" });
	await new Promise((resolve) => setTimeout(resolve, 200));
	assert.deepEqual(s.sent, []);
});

test("an id this session does not know is refused with what ends the commands of another", async () => {
	const s = await session("exit 0\n");
	s.emit("session_start", { reason: "startup" });
	const log = await inBackground(s, "c1", "sleep 60");
	await s.emit("session_shutdown", { reason: "reload" });
	await s.load();
	s.emit("session_start", { reason: "reload" });
	for (const name of ["bash_output", "kill_shell"]) await assert.rejects(s.follow(name, { id: jobId(log) }), /job_\w+.*reload/);
});

test("a long line and a long log are cut to their end", async () => {
	const s = await session("exit 0\n");
	s.emit("session_start", { reason: "startup" });
	const log = await inBackground(s, "c1", "yes é | head -n 60000; printf '%05000d' 7; echo end");
	await until("notice", () => s.sent.length > 0);
	const text = await s.follow("bash_output", { id: jobId(log), lines: 100000 });
	assert.ok(text.length < 40000 && text.endsWith("7end") && !text.includes("\ufffd"), String(text.length));
	assert.ok(text.split("\n").at(-1).length <= 2000);
});

test("a tool for background commands another extension provides keeps Bushi from adding its own, and the user is told", async () => {
	const s = await session("exit 0\n", { tools: [["kill_shell", "npm:other"]] });
	s.emit("session_start", { reason: "startup" });
	assert.equal(s.background.length, 0);
	assert.match(s.log(), /background-tool .*kill_shell/);
	assert.equal(s.notices.length, 1);
});

test("a log stops at its size limit, and the agent still reads the last lines and is told what the log lacks", async () => {
	const s = await session("exit 0\n");
	s.emit("session_start", { reason: "startup" });
	const log = await inBackground(s, "c1", "yes | head -c 21000000; echo; echo last; exit 4");
	await until("notice", () => s.sent.length > 0);
	assert.equal(statSync(log).size, 20 * 1024 * 1024);
	for (const text of [s.sent[0][0].content, await s.follow("bash_output", { id: jobId(log) })]) {
		assert.ok(text.includes("ended with exit code 4") && text.includes("only the first 20 MB") && text.endsWith("\nlast"), text);
	}
	const small = await inBackground(s, "c2", "echo little");
	await until("second notice", () => s.sent.length > 1);
	assert.ok(!s.sent[1][0].content.includes("only the first"), small);
});

const boundary = (extra) => ({ entries: [], toolResults: [], outcome: "completed", context: { contextMessages: [] }, ...extra });
const starting = () => ({ systemPromptOptions: { sections: {} } });

test("a command that ends during a run is told with the turn's results or before the run settles, never in the queue Escape empties", async () => {
	const s = await session("exit 0\n");
	s.emit("session_start", { reason: "startup" });
	await s.emit("before_agent_start", starting());
	const first = await inBackground(s, "c1", "exit 3");
	await until("end", async () => /exit code 3/.test(await s.follow("bash_output", { id: jobId(first) })));
	const turn = await s.emit("turn_end", boundary({ toolResults: [{}] }));
	assert.equal(turn.entries.length, 1);
	assert.ok(turn.entries[0].display && turn.entries[0].content.startsWith(jobId(first) + " ended"));
	const second = await inBackground(s, "c2", "exit 4");
	await until("end", async () => /exit code 4/.test(await s.follow("bash_output", { id: jobId(second) })));
	assert.equal(await s.emit("turn_end", boundary()), undefined);
	const settle = await s.emit("agent_before_settle", boundary());
	assert.ok(settle.continue && settle.entries.length === 1 && settle.entries[0].content.startsWith(jobId(second) + " ended"));
	await s.emit("agent_settled", { aborted: false });
	assert.deepEqual(s.sent, []);
});

for (const [how, end, wakes] of [["Escape ended", { aborted: true }, false], ["ended by itself", { aborted: false }, true]]) {
	test("a command that ended too late for a run that " + how + " is still told", async () => {
		const s = await session("exit 0\n");
		s.emit("session_start", { reason: "startup" });
		await s.emit("before_agent_start", starting());
		const log = await inBackground(s, "c1", "exit 3");
		await until("end", async () => /exit code 3/.test(await s.follow("bash_output", { id: jobId(log) })));
		await s.emit("agent_settled", end);
		assert.equal(s.sent.length, 1);
		assert.ok(s.sent[0][0].content.startsWith(jobId(log) + " ended"));
		assert.equal(s.sent[0][1].triggerTurn, wakes);
	});
}

test("a command that ends while Pi takes in the user's message waits for that message's run", async () => {
	const s = await session("sleep 0.6\n");
	s.emit("session_start", { reason: "startup" });
	const log = await inBackground(s, "c1", "sleep 0.2; exit 3");
	const input = s.emit("input", { text: "hi", source: "interactive" });
	await until("end", async () => /exit code 3/.test(await s.follow("bash_output", { id: jobId(log) })));
	await input;
	assert.deepEqual(s.sent, []);
	await s.emit("before_agent_start", starting());
	assert.equal(s.sent.length, 1);
	assert.deepEqual([s.sent[0][0].display, s.sent[0][1]], [true, { triggerTurn: false }]);
});

test("control codes of the output or the command never reach the terminal, and blank output is not called none", async () => {
	const s = await session("exit 0\n");
	s.emit("session_start", { reason: "startup" });
	await inBackground(s, "c1", "printf '\\033[2J\\033[3J\\033c\\033]0;title\\007\\033[31mred\\033[0m\\a\\n10%%\\r20%%\\r\\nend\\r\\n' # \u001b[2J");
	await until("notice", () => s.sent.length > 0);
	const { content } = s.sent[0][0];
	assert.doesNotMatch(content, /[\u0000-\u0009\u000b-\u001f\u007f-\u009f]/);
	assert.ok(content.endsWith("\nred\n20%\nend"), JSON.stringify(content));
	await inBackground(s, "c2", "printf '\\n\\n'");
	await until("second notice", () => s.sent.length > 1);
	assert.match(s.sent[1][0].content, /only blank lines/);
});

test("the wait of an earlier message does not end that of a later one", async () => {
	const s = await session("sleep 0.4\n", { timeoutMs: 1000 });
	s.emit("session_start", { reason: "startup" });
	const log = await inBackground(s, "c1", "sleep 1; exit 3");
	await s.emit("input", { text: "handled elsewhere", source: "interactive" });
	await new Promise((resolve) => setTimeout(resolve, 800));
	const input = s.emit("input", { text: "hi", source: "interactive" });
	await until("end", async () => /exit code 3/.test(await s.follow("bash_output", { id: jobId(log) })));
	await input;
	assert.deepEqual(s.sent, []);
	await until("the end of the wait", () => s.sent.length > 0);
	assert.equal(s.sent[0][1].triggerTurn, true);
});

test("a command that ends while Pi compacts before it answers a message waits for the answer's run", async () => {
	const s = await session("exit 0\n", { timeoutMs: 1000 });
	s.emit("session_start", { reason: "startup" });
	s.ctx.isIdle = () => false;
	await inBackground(s, "c1", "sleep 0.3; exit 3");
	await s.emit("input", { text: "hi", source: "interactive" });
	await new Promise((resolve) => setTimeout(resolve, 1500));
	assert.deepEqual(s.sent, []);
	await s.emit("before_agent_start", starting());
	assert.deepEqual(s.sent[0][1], { triggerTurn: false });
});

const footer = (mode) => (mode === "bypassPermissions" ? undefined : `permission mode: ${mode} (F8)`);
const relayedMode = async (s) => {
	await s.call("m");
	return s.relayed().permissionMode;
};
// startingWith is a session whose bushi answers its start with reply, and no call.
async function startingWith(reply, choose = (choices) => choices[0]) {
	const s = await asking({}, choose);
	writeFileSync(join(s.agentDir, "fake-bushi.sh"), record + `[ "$4" = session-start ] && printf '%s' '${JSON.stringify(reply)}'\nexit 0\n`);
	s.rules = join(s.agentDir, "bushi", "permissions.json");
	s.emit("session_start", { reason: "startup" });
	await s.start();
	return s;
}

test("while bushi does not answer, the file decides the mode as bushi reads it", async () => {
	for (const { name, content, mode } of JSON.parse(readFileSync(new URL("./permissions.test.json", import.meta.url), "utf8"))) {
		const s = await asking({}, (choices) => choices[0]);
		writeFileSync(join(s.agentDir, "fake-bushi.sh"), "exit 3\n");
		if (content !== null) writeFileSync(join(s.agentDir, "bushi", "permissions.json"), content);
		s.emit("session_start", { reason: "startup" });
		await s.start();
		assert.equal(s.statuses["bushi-mode"], footer(mode || "default"), name);
		assert.equal((await s.call("1")) === undefined, mode !== "dontAsk", name);
		assert.equal(s.questions.length, ["", "default"].includes(mode) ? 1 : 0, name);
		await s.emit("session_shutdown", {});
	}
});

test("a session keeps the mode it started in, and one that had none takes it once the file can be read", async () => {
	const s = await startingWith({ mode: "dontAsk" });
	writeFileSync(s.rules, "{");
	await s.start();
	assert.equal(await relayedMode(s), "dontAsk");
	await s.emit("session_shutdown", {});
	const broken = await startingWith({});
	writeFileSync(broken.rules, "{");
	await broken.emit("session_shutdown", {});
	broken.emit("session_start", { reason: "new" });
	await broken.start();
	assert.equal(await relayedMode(broken), undefined);
	assert.equal(broken.statuses["bushi-mode"], footer("default"));
	writeFileSync(broken.rules, '{"permissions":{"defaultMode":"acceptEdits","deny":[]}}');
	await broken.start();
	assert.equal(await relayedMode(broken), "acceptEdits");
	assert.equal(broken.statuses["bushi-mode"], footer("acceptEdits"));
	await broken.emit("session_shutdown", {});
});

test("/bushi:mode and F8 change the mode of the session, a reload keeps it, and the footer shows it", async () => {
	const s = await startingWith({ mode: "default" }, (choices) => choices[3]);
	const now = async (mode) => {
		assert.equal(s.statuses["bushi-mode"], footer(mode));
		assert.equal(await relayedMode(s), mode);
	};
	await now("default");
	await s.command("bushi:mode", " acceptEdits ");
	await now("acceptEdits");
	await s.emit("session_shutdown", { reason: "reload" });
	await s.load();
	s.emit("session_start", { reason: "reload" });
	await s.start();
	await now("acceptEdits");
	for (const mode of ["dontAsk", "bypassPermissions", "default"]) {
		await s.press("f8");
		await now(mode);
	}
	for (const args of ["plan", "dontAsk now", "dontAsk save now"]) {
		await s.command("bushi:mode", args);
		assert.match(s.notices.at(-1)[1], /default, acceptEdits, dontAsk or bypassPermissions/);
	}
	await now("default");
	await s.command("bushi:mode");
	assert.match(s.questions[0][0], /default/);
	await now("bypassPermissions");
	for (const mode of ["rpc", "print", "json"]) {
		s.ctx.mode = mode;
		await s.command("bushi:mode", "dontAsk save");
		await s.press("f8");
	}
	s.ctx.mode = "tui";
	await now("bypassPermissions");
	assert.equal(existsSync(s.rules), false);
	s.ctx.ui.select = async () => undefined;
	await s.command("bushi:mode");
	await now("bypassPermissions");
	await s.emit("session_shutdown", {});
	s.emit("session_start", { reason: "new" });
	await s.start();
	await now("default");
	await s.emit("session_shutdown", {});
});

test("/bushi:mode saves the mode new sessions start in only when asked, and changes nothing else of the file", async () => {
	const s = await startingWith({ mode: "default" });
	const kept = join(s.agentDir, "kept.json");
	const rules = { permissions: { deny: ["Bash(x)"], ask: ["Edit"], defaultMode: "default" }, other: 1 };
	writeFileSync(kept, JSON.stringify(rules));
	chmodSync(kept, 0o660);
	symlinkSync(kept, s.rules);
	const planted = join(s.agentDir, "planted.json");
	writeFileSync(planted, "mine");
	symlinkSync(planted, kept + ".tmp");
	await s.command("bushi:mode", "acceptEdits");
	assert.deepEqual(JSON.parse(readFileSync(kept, "utf8")), rules);
	await s.command("bushi:mode", "dontAsk save");
	assert.deepEqual(JSON.parse(readFileSync(kept, "utf8")), { ...rules, permissions: { ...rules.permissions, defaultMode: "dontAsk" } });
	assert.equal(statSync(kept).mode & 0o777, 0o660);
	assert.ok(lstatSync(s.rules).isSymbolicLink());
	assert.ok(!lstatSync(kept).isSymbolicLink());
	assert.equal(readFileSync(planted, "utf8"), "mine");
	assert.equal(await relayedMode(s), "dontAsk");
	for (const content of ["{", '{"permissions":[]}', null]) {
		if (content === null) renameSync(kept, kept + ".old");
		else writeFileSync(kept, content);
		await s.command("bushi:mode", "acceptEdits save");
		assert.match(s.notices.at(-1)[1], /could not be saved/);
		if (content !== null) assert.equal(readFileSync(kept, "utf8"), content);
		assert.equal(await relayedMode(s), "acceptEdits");
	}
	await s.emit("session_shutdown", {});
});

test("/bushi:permissions shows what bushi says, and adds or removes one rule once bushi finds it sound", async () => {
	const s = await startingWith({ mode: "default" });
	writeFileSync(join(s.agentDir, "fake-bushi.sh"), record + `case "$4 $(cat "$PI_CODING_AGENT_DIR/$4.json")" in "permissions "*'"list":""'*) echo '{"notice":"the rules"}';; "permissions "*bad*) echo '{"notice":"it matches nothing"}';; esac\nexit 0\n`);
	const rules = { permissions: { deny: ["Bash(x)"], defaultMode: "default" }, other: 1 };
	writeFileSync(s.rules, JSON.stringify(rules));
	const command = (args) => s.command("bushi:permissions", args);
	const now = () => JSON.parse(readFileSync(s.rules, "utf8"));
	const last = () => s.notices.at(-1)[1];
	globalThis[Symbol.for("bushi.permissions")].set("s1", new Set(["Bash(git tag *)"]));
	await command("");
	assert.equal(last(), "the rules");
	const { cwd, sessionId, ...sent } = JSON.parse(readFileSync(join(s.agentDir, "permissions.json"), "utf8"));
	assert.deepEqual(sent, { list: "", rule: "", sessionRules: ["Bash(git tag *)"], permissionMode: "default" });
	for (const args of ["deny", "forbid Bash(y)", "remove", "Bash(y)"]) {
		await command(args);
		assert.match(last(), /allow, ask or deny/);
	}
	await command("deny bad");
	assert.equal(last(), "it matches nothing");
	assert.deepEqual(now(), rules);
	await command("  deny   Bash(npm publish *) ");
	await command("deny Bash(npm publish *)");
	await command("ask Edit(a b.txt)");
	await command("allow Bash(y)");
	assert.deepEqual(now(), { permissions: { deny: ["Bash(x)", "Bash(npm publish *)"], defaultMode: "default", ask: ["Edit(a b.txt)"], allow: ["Bash(y)"] }, other: 1 });
	await command("remove Bash(x)");
	await command("remove Edit(a b.txt)");
	assert.deepEqual(now().permissions, { deny: ["Bash(npm publish *)"], defaultMode: "default", ask: [], allow: ["Bash(y)"] });
	const text = readFileSync(s.rules, "utf8");
	await command("remove Bash(git tag *)");
	assert.match(last(), /Removed/);
	assert.deepEqual([...globalThis[Symbol.for("bushi.permissions")].get("s1")], []);
	await command("remove Bash(z)");
	assert.match(last(), /No rule/);
	for (const mode of ["rpc", "print", "json"]) {
		s.ctx.mode = mode;
		await command("remove Bash(y)");
	}
	s.ctx.mode = "tui";
	// Bushi reads a key in any case, and the last one wins.
	const capital = '{"permissions":{"Deny":["Bash(x)"]}}';
	writeFileSync(s.rules, capital);
	await command("deny Bash(y)");
	assert.match(last(), /could not be changed[^]*Deny/);
	assert.equal(readFileSync(s.rules, "utf8"), capital);
	writeFileSync(s.rules, text);
	s.ctx.mode = "tui";
	writeFileSync(join(s.agentDir, "fake-bushi.sh"), "exit 3\n");
	await command("remove Bash(y)");
	assert.match(last(), /did not answer/);
	assert.equal(readFileSync(s.rules, "utf8"), text);
	await s.emit("session_shutdown", {});
});

test("an agent's calls are checked as its session's, naming the agent", async () => {
	const tools = ["read", "bash", "edit", "write"].map((name) => [name, "builtin"]);
	const s = await session(record + `case "$4" in tool-call) echo '{"context":"see the plan"}';; tool-result) echo '{"context":"a finding"}';; esac\n`, { tools, hasUI: false, agent: ["bushi-writer", "a1", "parent"] });
	s.ctx.mode = "print";
	globalThis[Symbol.for("bushi.modes")].set("parent", "dontAsk");
	s.emit("session_start", { reason: "startup" });
	assert.deepEqual(s.registered.map(({ name, executionMode }) => [name, executionMode]), ["bash", "powershell", "edit", "write"].filter((name) => name !== "powershell").map((name) => [name, "sequential"]));
	await s.emit("input", { text: "Fix it.", source: "rpc" });
	const edit = call("edit", "c1", { path: "a.go" });
	assert.equal(await s.emit("tool_call", edit), undefined);
	assert.deepEqual(JSON.parse(readFileSync(join(s.agentDir, "tool-call.json"), "utf8")), {
		cwd: s.agentDir, sessionId: "parent", agentId: "a1", agentType: "bushi-writer", piVersion: "1.11.0", toolName: "edit", toolCallId: "c1", input: { path: "a.go" }, isError: false, mode: "print", runningJobs: 0, screen: false, sessionRules: [], permissionMode: "dontAsk", agentTasks: ["Fix it."],
	});
	assert.deepEqual((await s.emit("tool_result", result(edit, "done"))).content.map(({ text }) => text), ["done", "see the plan", "a finding"]);
});

test("an agent has nothing that belongs to its session", async () => {
	const s = await session(record, { agent: ["bushi-writer", "a1", "parent"] });
	const modes = globalThis[Symbol.for("bushi.modes")];
	modes.set("parent", "acceptEdits");
	s.emit("session_start", { reason: "startup" });
	await s.emit("input", { text: "yes, chain", source: "interactive" });
	await s.emit("session_shutdown", { reason: "quit" });
	assert.deepEqual([s.background, Object.keys(s.commands), Object.keys(s.keys), modes.get("parent")], [[], [], [], "acceptEdits"]);
	for (const event of ["before_agent_start", "agent_before_settle", "turn_end", "session_compact", "agent_start", "agent_settled"]) assert.equal(s.handlers[event], undefined, event);
	for (const event of ["session-start", "input"]) assert.ok(!existsSync(join(s.agentDir, event + ".json")), event);
});

test("an agent is opened with the tools, skills and prompt of its type, and an unknown one is refused", async () => {
	const s = await session("exit 0\n");
	const { agentSpec } = await import(pathToFileURL(join(s.agentDir, "bushi", "package", "index.ts")).href);
	const { extension, ...spec } = agentSpec("bushi-writer", "a1", "parent");
	assert.deepEqual([typeof extension, spec], ["function", { id: "a1", tools: ["read", "edit"], skills: true, prompt: "You write." }]);
	for (const name of ["other", "toString"]) assert.throws(() => agentSpec(name, "a1", "parent"), /no agent (other|toString).*bushi-writer/);
});

// withAgents is a session whose bushi asks about every call, and a way to load agents of it, each with a context
// without a screen, as Pi gives them.
async function withAgents(reply, choose, options) {
	const s = await asking(reply, choose, options);
	const { default: extension, agentSpec } = await import(pathToFileURL(join(s.agentDir, "bushi", "package", "index.ts")).href);
	const load = (serve) => {
		const handlers = {};
		serve({ on: (name, handler) => (handlers[name] = handler), registerCommand() {}, registerShortcut() {}, registerTool() {}, getAllTools: () => [], getActiveTools: () => [], setActiveTools() {}, getSettings: () => ({}), sendMessage() {} });
		return handlers;
	};
	const main = load(extension);
	await main.session_start({ reason: "startup" }, s.ctx);
	const agent = (id) => {
		const handlers = load(agentSpec("bushi-writer", id, "s1").extension);
		const ctx = { cwd: s.agentDir, mode: "print", hasUI: false, ui: { select: () => assert.fail("asked on the agent's own screen"), notify: () => assert.fail("told on the agent's own screen") }, sessionManager: { getSessionId: () => "child-" + id } };
		return { ctx, call: (signal) => handlers.tool_call({ toolName: "bash", toolCallId: id, input: { command: "x" } }, { ...ctx, signal }) };
	};
	return Object.assign(s, { agent, main, mainCall: () => main.tool_call({ toolName: "bash", toolCallId: "m", input: { command: "x" } }, s.ctx) });
}

test("an agent asks on its session's screen, one question at a time, and an answer for the session holds for all", async () => {
	let open = 0;
	const s = await withAgents(question, async (choices, n) => {
		assert.equal(++open, 1);
		await new Promise((resolve) => setTimeout(resolve, 20));
		open--;
		return choices[n === 1 ? 2 : n === 2 ? 0 : 1];
	});
	assert.equal((await s.agent("a1").call()).block, true);
	assert.equal(s.questions[0][0], "bushi-writer (a1) asks:\n\nRun it?");
	// Bushi answers these in any order; the last one finds the answer given for the session.
	assert.deepEqual(await Promise.all([s.agent("a2").call(), s.mainCall(), s.agent("a3").call()]), [undefined, undefined, undefined]);
	assert.equal(s.questions.length, 3);
	for (const [text] of s.questions) assert.match(text, /^(bushi-writer \(a\d\) asks:\n\n)?Run it\?$/);
	await s.agent("a4").call();
	assert.deepEqual([s.relayed().screen, s.relayed().sessionRules], [true, ["Bash(x)"]]);
	await s.main.session_shutdown({ reason: "quit" }, s.ctx);
	assert.deepEqual([(await s.agent("a5").call()).block, s.relayed().screen, s.questions.length], [true, false, 3]);
});

test("stopping an agent takes back its question", async () => {
	const stop = new AbortController();
	const s = await withAgents(question, () => new Promise(() => {}));
	s.ctx.ui.select = (text, choices, { signal }) => new Promise((resolve) => signal?.addEventListener("abort", () => resolve(undefined)));
	const answer = s.agent("a1").call(stop.signal);
	setTimeout(() => stop.abort(), 100);
	assert.equal((await answer).block, true);
});

test("an agent is refused at once when its session has no screen", async () => {
	const s = await withAgents(question, () => assert.fail("asked"), { hasUI: false });
	await s.agent("a1").call();
	assert.equal(s.relayed().screen, false);
});

test("a call of an agent that bushi did not answer follows the session's mode, and the user is told once", async () => {
	const s = await withAgents(question, (choices) => choices[0]);
	// The session's own start is over, so what fails from here on is an agent's call.
	await s.main.before_agent_start({ systemPromptOptions: { sections: {} } }, s.ctx);
	assert.deepEqual(s.notices, []);
	writeFileSync(join(s.agentDir, "fake-bushi.sh"), "exit 3\n");
	const modes = globalThis[Symbol.for("bushi.modes")];
	for (const [mode, blocked, asked] of [["bypassPermissions", undefined, 0], ["dontAsk", true, 0], ["default", undefined, 1]]) {
		modes.set("s1", mode);
		assert.deepEqual([(await s.agent(mode).call())?.block, s.questions.length], [blocked, asked], mode);
	}
	assert.match(s.questions[0][0], /^bushi-writer \(default\) asks:\n\nBushi could not check this call/);
	assert.equal(s.notices.filter(([, text]) => /did not answer/.test(text)).length, 1);
});
