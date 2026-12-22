// The commands the agent runs in the background: their processes and their logs. Which ones may run is bushi's decision.
import { randomBytes } from "node:crypto";
import { closeSync, mkdtempSync, openSync, rmSync, writeSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { createLocalBashOperations } from "@earendil-works/pi-coding-agent";

export function createJobs() {
	const running = new Map<string, { stop: AbortController; ended: Promise<void> }>();
	let dir: string | undefined;

	function start(command: string, cwd: string, shellPath?: string): { id: string; log: string } {
		const shell = createLocalBashOperations({ shellPath });
		// Only the user can read this directory.
		dir ??= mkdtempSync(join(tmpdir(), "bushi-jobs-"));
		// Not a number in order, which a reload would give again to another command.
		const id = `job_${randomBytes(3).toString("hex")}`;
		const log = join(dir, `${id}.log`);
		const file = openSync(log, "wx", 0o600);
		const write = (data: Buffer | string) => {
			try {
				writeSync(file, data as string);
			} catch {} // A full disk must not end Pi, which nothing else would catch this for.
		};
		const stop = new AbortController();
		const ended = shell
			.exec(command, cwd, { onData: write, signal: stop.signal })
			.then(() => {}, (error) => write(`${error.message}\n`))
			.finally(() => {
				closeSync(file);
				running.delete(id);
			});
		running.set(id, { stop, ended });
		return { id, log };
	}

	// stopAll ends every command with the processes it started, and removes the logs.
	async function stopAll() {
		const jobs = [...running.values()];
		for (const { stop } of jobs) stop.abort();
		await Promise.race([Promise.all(jobs.map(({ ended }) => ended)), sleep(2000, undefined, { ref: false })]);
		if (dir) rmSync(dir, { recursive: true, force: true });
		dir = undefined;
	}

	return { start, stopAll, running: () => running.size };
}
