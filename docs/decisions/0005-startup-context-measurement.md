# 0005. Startup context measurement

- Status: Accepted
- Date: 2026-11-27

## Context

Every ported feature must show what it costs in session context. Without a fixed method and baseline, numbers are not comparable.

## Decision

- Estimate: characters / 4 over everything Bushi injects at session start: system prompt file sections, SessionStart hook output, skill and agent descriptions, output style, MCP server instructions.
- Cross-check: `/context` in a fresh Claude Code session, which also covers MCP tool schemas.
- Baseline: the same measurement with an empty `CLAUDE_CONFIG_DIR` (plain Claude Code), and with the base project installed in its own directory.
- Each feature PR records startup tokens before and after.

## Consequences

- chars/4 is an estimate; `/context` is the reference when they disagree.

## Amendment 2026-11-28

- Reference measurement: first-request input tokens (`input_tokens + cache_creation_input_tokens + cache_read_input_tokens` of the first assistant message) from `claude -p --model haiku --output-format stream-json --verbose -- "Reply with OK."`, with Bushi installed against not installed, in the same config directory. `/context` stays a cross-check.
- Run the two sides interleaved, at least 4 runs per side, and compare medians: sides measured one after the other drifted by up to about 300 tokens, a drift that comes from the config directory, not from Bushi. A margin smaller than that drift counts as at the limit.
- Install the binary under test from one fixed path, so each install replaces Bushi's SessionStart hook instead of adding another.
- What is gated and what is only reported: docs/feature-decisions.md, Thresholds (start-up budget and total start-up context).
