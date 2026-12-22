// The commands the agent runs in the background: their processes and their logs. Which ones may run is bushi's decision.
import { execFileSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { closeSync, existsSync, mkdtempSync, openSync, readFileSync, rmSync, writeSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { stripVTControlCharacters } from "node:util";
import { setTimeout as sleep } from "node:timers/promises";
import { createLocalBashOperations } from "@earendil-works/pi-coding-agent";

// signals are those Pi ends on in good order, with a listener of its own.
const signals = ["SIGTERM", "SIGHUP"] as const;

function shellPid(file: string): number {
	try {
		return Number(readFileSync(file, "utf8"));
	} catch {
		return 0; // The shell has not written it yet.
	}
}

// processes are the shells whose pids are in files and all they started, at any depth. A pid that is not a child of
// this process is no shell of ours: the file is empty, or another program got the pid.
export function processes(files: string[]): number[] {
	try {
		const table = execFileSync("ps", ["-A", "-o", "pid=,ppid="], { encoding: "utf8", timeout: 1000 });
		const children = Map.groupBy(table.trim().split("\n").map((line) => line.trim().split(/\s+/).map(Number)), ([, parent]) => parent);
		const own = new Set((children.get(process.pid) ?? []).map(([pid]) => pid));
		const found = new Set(files.map(shellPid).filter((pid) => own.has(pid)));
		// A set visits what is added to it on the way.
		for (const pid of found) for (const [child] of children.get(pid) ?? []) found.add(child);
		return [...found];
	} catch {
		return [];
	}
}

type Job = {
	id: string;
	command: string;
	log: string;
	pidFile: string;
	stop: AbortController;
	ended: Promise<void>;
	stopped: boolean;
	// size is all it has written, more than the log keeps; last is the end of it.
	size: number;
	last: Buffer;
	// end says how it ended; none while it runs.
	end?: string;
};

const logLimit = 20 * 1024 * 1024;
const tailBytes = 32 * 1024;

// plain is text as a terminal would leave it, without codes that act on the one it is shown in.
const plain = (text: string) =>
	stripVTControlCharacters(text)
		.split("\n")
		.map((line) => line.replace(/\r+$/, "").replace(/^.*\r/, "").replaceAll("\t", "    ").replace(/[\x00-\x1f\x7f-\x9f]/g, ""))
		.join("\n");

// lastLines are at most so many of the last lines written, each cut to its own end.
function lastLines({ last, size }: Job, lines: number): string {
	let text = last.toString("utf8").trimEnd();
	// What the cut left of a line or of a character.
	if (size > last.length) text = text.slice(text.indexOf("\n") + 1).replace(/^\ufffd+/, "");
	return plain(text).trimEnd().split("\n").slice(-lines).map((line) => line.slice(-2000)).join("\n");
}

function describe(job: Job, lines = 20): string {
	const { id, end = "is running", command, log, size } = job;
	const text = lastLines(job, lines);
	const cut = size > logLimit ? ` (only the first ${logLimit / 1024 / 1024} MB of its output)` : "";
	return `${id} ${end}\nCommand: ${plain(command.slice(0, 500))}\nLog: ${log}${cut}\n${text ? `Last lines:\n${text}` : size > 0 ? "It has written only blank lines" : "It has written no output"}`;
}

// createJobs keeps the commands of one session; onEnd gets what to say of one that ended without being stopped.
export function createJobs(onEnd: (text: string) => void) {
	const jobs = new Map<string, Job>();
	const running = () => [...jobs.values()].filter(({ end }) => !end);
	let dir: string | undefined;

	function find(id: string): Job {
		const job = jobs.get(id);
		if (!job) throw new Error(`This session has no background command ${id}: a reload or a change of session ends them all and removes their logs`);
		return job;
	}

	// kill ends each shell and what it started: Pi stops the shell's process group only, which a command such as
	// timeout leaves.
	function kill(stopping: Job[]) {
		for (const job of stopping) job.stopped = true;
		for (const pid of processes(stopping.map(({ pidFile }) => pidFile))) {
			try {
				process.kill(pid, "SIGKILL");
			} catch {} // It has just ended.
		}
	}
	const killAll = () => kill(running());

	async function stop(stopping: Job[]) {
		kill(stopping);
		for (const job of stopping) job.stop.abort();
		await Promise.race([Promise.all(stopping.map(({ ended }) => ended)), sleep(2000, undefined, { ref: false })]);
	}

	function start(command: string, cwd: string, { shellPath, commandPrefix = "" }: { shellPath?: string; commandPrefix?: string }): { id: string; log: string } {
		const shell = createLocalBashOperations({ shellPath });
		// Only the user can read this directory.
		if (!dir || !existsSync(dir)) dir = mkdtempSync(join(tmpdir(), "bushi-jobs-"));
		// Not a number in order, which a reload would give again to another command.
		const id = `job_${randomBytes(3).toString("hex")}`;
		const log = join(dir, `${id}.log`);
		const file = openSync(log, "wx", 0o600);
		// Pi does not tell the shell's pid. The shell waits for what the command leaves with &: once it ends, nothing
		// leads to those processes. The trap comes after the user's prefix, which could replace it.
		const pidFile = join(dir, `${id}.pid`);
		const script = [`echo $$ > '${pidFile.replaceAll("'", "'\\''")}'`, commandPrefix, "trap wait EXIT", command].join("\n");
		const job: Job = { id, command, log, pidFile, stop: new AbortController(), ended: Promise.resolve(), stopped: false, size: 0, last: Buffer.alloc(0) };
		const write = (data: Buffer) => {
			const room = logLimit - job.size;
			job.size += data.length;
			job.last = Buffer.concat([job.last, data.subarray(-tailBytes)]).subarray(-tailBytes);
			try {
				if (room > 0) writeSync(file, data.subarray(0, room));
			} catch {} // A full disk must not end Pi, which nothing else would catch this for.
		};
		jobs.set(id, job);
		job.ended = shell
			.exec(script, cwd, { onData: write, signal: job.stop.signal })
			.then(({ exitCode }) => `ended with exit code ${exitCode}`, (error) => `could not run: ${error.message}`)
			.then((end) => {
				closeSync(file);
				job.end = job.stopped ? "was stopped" : end;
				if (!job.stopped) onEnd(describe(job));
			});
		// On a signal Pi stops the shells before it tells the extensions, and then nothing leads to their processes.
		for (const signal of signals) process.off(signal, killAll).prependListener(signal, killAll);
		return { id, log };
	}

	// stopAll ends every command with the processes it started, and removes the logs.
	async function stopAll() {
		await stop(running());
		if (dir) rmSync(dir, { recursive: true, force: true });
		dir = undefined;
		for (const signal of signals) process.off(signal, killAll);
	}

	async function stopOne(id: string): Promise<string> {
		const job = find(id);
		if (job.end) return `${id} had already ended: it ${job.end}`;
		await stop([job]);
		return `${id} ${job.end ?? "is still stopping"}`;
	}

	// listed names each command that runs by its first line.
	const listed = () =>
		running().map(({ id, command }) => {
			const [first, ...rest] = plain(command.trim()).split("\n");
			return `${id}: ${first.slice(0, 200)}${rest.length > 0 || first.length > 200 ? " ..." : ""}`;
		});

	return { start, stopAll, stopOne, listed, output: (id: string, lines?: number) => describe(find(id), lines), running: () => running().length };
}
