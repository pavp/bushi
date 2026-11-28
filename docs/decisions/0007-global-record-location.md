# 0007. Global record and lock location

- Status: Accepted
- Date: 2026-11-28

## Context

Bushi installs per config directory (ADR 0003), but some state spans all of them: the list of installs that upgrade converges and doctor `--all` inspects, and the Engram state Bushi owns (the protocol mode it changed, and the binary when Bushi installed it). That state cannot live inside any one `CLAUDE_CONFIG_DIR`. This was an open decision for M8 (`docs/roadmap/phase-3.md`).

## Decision

- The global record is `~/.bushi/installs.json` (schema 1), written atomically with mode 600. `BUSHI_HOME`, when set, replaces `~/.bushi` and must be absolute.
- The global lock is `~/.bushi/lock`, a separate file that is never renamed, because an atomic rename would replace the file a `flock` holds.
- A run that takes both locks takes the global lock first, then the config directory's `bushi/lock`.
- `os.UserConfigDir` is not used: on macOS it is `~/Library/Application Support`, a path with spaces that differs per system. `~/.bushi` sits next to `~/.engram`, whose state the record governs.

## Consequences

- The record keeps an install's config directory, cleaned, and its runtime id. Engram ownership is recorded once for the user, not per directory; plugin ownership stays in each directory's manifest.
- Uninstall never deletes `~/.bushi`. Downloaded binaries live under `~/.bushi/bin`.
- A newer schema than the binary reads is refused with "upgrade bushi", naming the file.
