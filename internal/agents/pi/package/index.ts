// Bushi's Pi extension: it only relays Bushi's content and decisions; policy lives in the bushi binary.
import { readFileSync } from "node:fs";
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

// Read once per load, so an upgrade during a session never changes its system prompt and drops the cache.
const instructions = readFileSync(new URL("./instructions.md", import.meta.url), "utf8").trim();

export default function bushi(pi: ExtensionAPI) {
	pi.on("before_agent_start", (event) => {
		event.systemPromptOptions.sections.bushi = instructions;
	});
}
