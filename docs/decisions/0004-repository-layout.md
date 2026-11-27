# 0004. Repository layout and adapter model

- Status: Accepted; adapter model superseded by 0006
- Date: 2026-11-27

## Context

Ported base-project packages need a predictable place to land, and the adapter abstraction is what keeps Bushi extensible.

## Decision

- Module path: `github.com/pavp/bushi`.
- `cmd/bushi/`: entry point only.
- `internal/`: all packages, keeping the base project's package names where a package is ported (`agents/`, `components/`, `planner/`, `pipeline/`, ...).
- `internal/agents/`: an `Adapter` interface modeled on the base project's adapter interface (identity, detection, config paths, injection strategies, optional capabilities), trimmed to what Claude Code needs; plus `internal/agents/claude/`.
- `docs/`: decisions and feature analysis.

## Consequences

- Feature code asks the adapter for paths and strategies instead of switching on the runtime.
- Interface methods are added when a ported feature needs them, not up front.
