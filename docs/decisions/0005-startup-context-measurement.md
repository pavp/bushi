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
