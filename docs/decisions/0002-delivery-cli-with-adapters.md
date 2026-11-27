# 0002. Delivery: CLI installer with runtime adapters

- Status: Accepted
- Date: 2026-11-27

## Context

Bushi targets Claude Code first but must be extensible to other coding agents later.

The Claude Code plugin reference (https://code.claude.com/docs/en/plugins-reference, read 2026-11-27) states:

- A plugin can ship skills, commands, agents, hooks, MCP servers, LSP servers, output styles and workflows.
- A `CLAUDE.md` at the plugin root is not loaded as context; instructions must live in skills (or be injected by hooks).

A plugin is Claude Code specific and cannot manage the user's system prompt file.

## Decision

Bushi is a CLI installer with one adapter per runtime: the adapter describes the configuration and core writes it (ADR 0006). Claude Code is the only adapter at first. Emitting a Claude Code plugin from the Claude adapter remains an option, to be decided per feature.

## Consequences

- Adding a runtime means adding an adapter, not touching feature code.
- Bushi owns install, upgrade and uninstall of what it writes (no backup; see `docs/feature-decisions.md`).
- Whether plugin-level settings can set permissions was not verified; settings stay written by the installer.
