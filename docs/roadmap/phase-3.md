# Phase 3 roadmap

Confirmed by the user on 2026-11-27. Forecast: 10,150-17,715 changed lines; slice budget 400 (default).

## Milestones

| Milestone | Scope | Forecast (changed lines) |
|---|---|---|
| M1 | Working instructions content: output style, persona, writer, verifier and explorer agents, skill loading | 940-1,645 |
| M2 | Foundation: config, install hardening, `.claude.json` writer, adapter refactor | 950-1,750 |
| M3 | Skills | 600-1,250 |
| M4 | Permissions and Context7 | 430-775 |
| M5 | Doctor | 900-1,700 |
| M6 | Task document and `bushi risk` | 1,160-1,920 |
| M7 | Hooks | 1,500-2,500 |
| M8 | Engram, global record and uninstall steps | 1,315-2,180 |
| M9 | Model override | 355-615 |
| M10 | Upgrade and `install.sh` | 1,400-2,280 |
| M11 | TUI | 600-1,100 |

## Delivery

- One chain per milestone: a draft tracker branch from `main`, slice branches merged into it bottom-up, then the tracker into `main`. Never grouped with `gh stack` (a stack would merge the draft tracker).
- Each milestone is re-forecast and sliced when it starts.
- Plans and design decisions are reviewed by an independent agent before they are adopted.

## Open decisions

- Config format (M2): decided 2026-11-27, JSON at `<config dir>/bushi/config.json` (see feature decisions, Thresholds).
- Task-document grammar (M6).
- Global record and lock location (M8).
- Release infrastructure (M10).
- TUI library (M11).

## Follow-ups found in M2

Found while verifying M2 (2026-11-27); none blocks M2.

- Hook identity includes the absolute binary path (M7, M10). An upgrade that moves the binary (new install prefix, versioned path) leaves Bushi's old `SessionStart` hook in `settings.json`; the existing-configuration warning reports it as a foreign hook, and uninstall never removes it. Fix with the stable invocation path, or recognize any `<path>/bushi hook <event>` command as Bushi's.
- Uninstall deletes the user's `bushi/config.json` with the `bushi/` directory (Uninstall). Documented behavior, but it loses the user's thresholds and opt-outs; decide whether uninstall keeps it or reports it.
- A failed install leaves an empty `bushi/lock` when `bushi/` already existed (for example a config file was there).
- The newer-schema config error does not name the file or the schema numbers.
- A write by another program landing between Bushi's re-read of a shared JSON file and its rename is lost; the re-read, compare and retry only covers changes before the compare.

## Proposed: milestone support in Bushi

Status: proposal, not designed. Bushi plans and slices one task at a time; nothing tracks a roadmap of milestones above task documents, and the slicing skill has no milestone concept. Bushi should support milestones officially: a versioned roadmap, each milestone linked to its task document and chain, re-forecast and sliced when it starts. Candidate homes: M3 (Bushi's own skills) or M6 (task-document grammar).
