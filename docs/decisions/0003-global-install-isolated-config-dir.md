# 0003. Install scope: global, isolated by CLAUDE_CONFIG_DIR

- Status: Accepted
- Date: 2026-11-27

## Context

Bushi must be comparable side by side with other harnesses and with plain Claude Code, without their configurations leaking into each other.

## Decision

Bushi installs into the global Claude Code config directory, resolved from `CLAUDE_CONFIG_DIR` when set, else `~/.claude`. Comparisons run with a dedicated directory per harness, for example:

```sh
CLAUDE_CONFIG_DIR="$HOME/.claude-bushi" claude
CLAUDE_CONFIG_DIR="$HOME/.claude-baseline" claude
```

## Consequences

- The installer writes no per-project files. At runtime, large tasks create `.bushi/tasks/` in the project, excluded from git through `.git/info/exclude`.
- `CLAUDE_CONFIG_DIR` does not isolate a repository's own `CLAUDE.md` or `.claude/settings.json`; comparisons use separate worktrees when that matters.
