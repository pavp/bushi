// The commands the agent runs in the background: their processes and their logs. Which ones may run is bushi's decision.
import { execFile } from "node:child_process";
import { randomBytes } from "node:crypto";
import { closeSync, existsSync, mkdtempSync, openSync, readFileSync, rmSync, writeSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { promisify } from "node:util";
import { createLocalBashOperations } from "@earendil-works/pi-coding-agent";

function shellPid(file: string): number {
	try {
		return Number(readFileSync(file, "utf8"));
	} catch {
		return 0; // The shell has not written it yet.
	}
}

// descendants are the processes started, at any depth, by those whose pids are in files.
export async function descendants(files: string[]): Promise<number[]> {
	try {
		// An empty file reads as 0, the parent of every process.
		const found = new Set(files.map(shellPid).filter((pid) => pid > 1));
		const { stdout } = await promisify(execFile)("ps", ["-A", "-o", "pid=,ppid="], { timeout: 1000 });
		const children = Map.groupBy(stdout.trim().split("\n").map((line) => line.trim().split(/\s+/).map(Number)), ([, parent]) => parent);
		// A set visits what is added to it on the way.
		for (const pid of found) for (const [child] of children.get(pid) ?? []) found.add(child);
		return [...found];
	} catch {
		return [];
	}
}

export function createJobs() {
	const running = new Map<string, { stop: AbortController; ended: Promise<void>; pidFile: string }>();
	let dir: string | undefined;

	function start(command: string, cwd: string, { shellPath, commandPrefix = "" }: { shellPath?: string; commandPrefix?: string }): { id: string; log: string } {
		const shell = createLocalBashOperations({ shellPath });
		// Only the user can read this directory.
		if (!dir || !existsSync(dir)) dir = mkdtempSync(join(tmpdir(), "bushi-jobs-"));
		// Not a number in order, which a reload would give again to another command.
		const id = `job_${randomBytes(3).toString("hex")}`;
		const log = join(dir, `${id}.log`);
		const file = openSync(log, "wx", 0o600);
		const write = (data: Buffer | string) => {
			try {
				writeSync(file, data as string);
			} catch {} // A full disk must not end Pi, which nothing else would catch this for.
		};
		// Pi does not tell the shell's pid. The shell waits for what the command leaves with &: once it ends, nothing
		// leads to those processes. The trap comes after the user's prefix, which could replace it.
		const pidFile = join(dir, `${id}.pid`);
		const script = [`echo $$ > '${pidFile.replaceAll("'", "'\\''")}'`, commandPrefix, "trap wait EXIT", command].join("\n");
		const stop = new AbortController();
		const ended = shell
			.exec(script, cwd, { onData: write, signal: stop.signal })
			.then(() => {}, (error) => write(`${error.message}\n`))
			.finally(() => {
				closeSync(file);
				running.delete(id);
			});
		running.set(id, { stop, ended, pidFile });
		return { id, log };
	}

	// stopAll ends every command with the processes it started, and removes the logs.
	async function stopAll() {
		const jobs = [...running.values()];
		// Pi stops the shell's process group only, which a command such as timeout leaves.
		const processes = await descendants(jobs.map(({ pidFile }) => pidFile));
		for (const { stop } of jobs) stop.abort();
		for (const pid of processes) {
			try {
				process.kill(pid, "SIGKILL");
			} catch {} // It ended with the group.
		}
		await Promise.race([Promise.all(jobs.map(({ ended }) => ended)), sleep(2000, undefined, { ref: false })]);
		if (dir) rmSync(dir, { recursive: true, force: true });
		dir = undefined;
	}

	return { start, stopAll, running: () => running.size };
}
