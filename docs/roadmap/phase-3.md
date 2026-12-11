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
| M6 | Task document and `bushi risk` (re-forecast 2026-11-28: 2,570-3,850) | 1,160-1,920 |
| M7 | Hooks, plus `bushi task status`, `bushi task compact` and the task document backup copy moved from M6 (2026-11-28) | 1,870-3,130 |
| M8 | Engram, global record and uninstall steps (re-forecast 2026-11-28: 3,489-4,689) | 1,315-2,180 |
| M9 | Model override (re-forecast 2026-11-28: 490-860) | 355-615 |
| M10 | Upgrade and `install.sh` (re-forecast 2026-11-28: 1,730-2,960; built in 15 slices, 2,827 changed lines with the roadmap update) | 1,400-2,280 |
| M11 | TUI (re-forecast 2026-11-28: 1,410-2,450; built in 10 slices, 1,794 changed lines without `go.sum`) | 600-1,100 |
| M12 | Hardening after v0.2.0: brew upgrade and exit codes, context backstop read-back, config error reporting, test isolation, per-slice size measurement, engram brew refresh gate, doctor attribution and Context7 project key, uninstall Engram steps and leftovers, failed-install lock, home memory files in a separate config directory, docs (built in 12 slices, about 1,600 changed lines) | 635-1,310 |
| M13 | Guardrails (plan confirmed 2026-11-29, extended from user checkpoints): `bushi trial analyze` and `compare` to measure re-tests (experimental); hook version in reports; prompt counter; checkpoints recorded in the task document and honoured at Stop; `PreCompact` summary; commit checks (staging in the same command, conflict markers, Conventional subject, `Risk:` trailer, default branch, slice budget, secrets) with a post-check; context zones from the effective auto-compact window, delivered at unit boundaries; writer launch guard; verifier bound at Stop and before push or PR creation; `task status`, `task compact`, upgrade and uninstall fixes (built in 25 slices, 5295 changed lines without `go.sum` and the render golden) | 3,050-5,215 |

## Delivery

- One chain per milestone: a draft tracker branch from `main`, slice branches merged into it bottom-up, then the tracker into `main`. Never grouped with `gh stack` (a stack would merge the draft tracker).
- Each milestone is re-forecast and sliced when it starts.
- Plans and design decisions are reviewed by an independent agent before they are adopted.

## Start-up budget targets

Set 2026-11-28 after M4, when Bushi-authored start-up text stood at 5,877 of 5,900 estimated tokens (23 left).

- M6 must free start-up text: at least 250 estimated tokens net (target 250-400), measured by `TestStartupContentFitsTheBudget` before and after and live per ADR 0005. Main lever: the task-document grammar in the prompt (frontmatter keys, body sections, task and log line formats, about 475 estimated tokens) shrinks to what a first valid write needs once the validator blocks with a reason; the announcer replaces the session-start lookup rule (about 75). `bushi risk` frees nothing (the risk line stays self-declared). Re-run the Haiku slicing scenario (8 runs) on the reduced text.
- M7 is expected to free 100-150 more (context backstop and size hook rules), while its hook output adds to the reported total.
- Behavioral evidence for a prompt cut: every moved or removed rule gets one scenario where it must fire and one where it must stay silent, old and new text run interleaved on Haiku. A rule a hook enforces needs 8 passing runs per scenario; a rule moved or cut with nothing enforcing it needs at least 20, since 8 of 8 only bounds the real failure rate below about 31% at 95% confidence (20 of 20: about 14%).
- M6 builds that scenario set and re-checks the three routing phrases M4 removed (no polling, the verifier checks only committed work, an explorer maps an unfamiliar bugfix flow), whose only evidence so far is 8 slicing runs that do not exercise them.
- Options to keep the same behavior with fewer tokens (research 2026-11-28), each in the milestone that already touches that text:
  - M6: the validator plus a `bushi task new` scaffold that carries the document format, leaving one prompt line for the grammar (about 350-450 estimated tokens); the announcer replaces the session-start lookup.
  - M7: the context and size hooks replace their rules (with the M6 announcer, about 150-250); the delegation-prompt rules move into a skill loaded before launching a Bushi agent, backed by a hook that rejects a prompt missing its sections (about 600-800, needs its own delegation scenario); testing and blocking-prompt rules that only workers need move into agent bodies (300-450, higher risk because the parent also writes inline).
  - M8: the Engram rules arrive as hook or MCP server text instead of output-style text (avoids the 150-250 addition).
  - Any milestone: dedup and tables without removing a rule (200-400, 20-run evidence required).
  - Not recommended: a path-scoped rule for the task-document grammar (it loads only when the file is touched, too late for the first write).
- Expected additions to Bushi-authored text, M5-M11: about 230-480 estimated tokens, mostly the Engram rules in M8 (150-250; more if M8 falls back to the base Engram block). Each milestone plans its additions against the headroom left by the previous one.

## Open decisions

- Config format (M2): decided 2026-11-27, JSON at `<config dir>/bushi/config.json` (see feature decisions, Thresholds).
- Task-document grammar (M6).
- Global record and lock location (M8): decided 2026-11-28, `~/.bushi/installs.json` and `~/.bushi/lock` (ADR 0007).
- Release infrastructure (M10): decided 2026-11-28, public repository, GoReleaser with the `pavp/homebrew-tap` formula, sha256 checksums without signing (see feature decisions, Upgrade).
- TUI library (M11): decided 2026-11-28, Bubble Tea v2 (see feature decisions, TUI).

## Follow-ups found in proactive saving

Found 2026-11-28 while measuring unprompted saves on Opus (feature decisions, Engram).

- A root cause the agent finds on its own was saved 0/5 (S1, a generic Go time-zone bug); measure it on a fixture whose cause is specific to the repository before deciding whether it is a gap or Engram's selectivity working.
- Engram's reminder fires only on a user prompt (after 15 minutes without a save), so a long autonomous turn never gets it; a `PostToolBatch` clock nudge (once per 15 minutes without a save, naming Engram, allowing "nothing to save") is the candidate, built only if a multi-turn baseline shows the gap.
- Opus runs cost about 0.22-0.45 USD each (API-equivalent); keep batches small and reuse the one-turn harness where the question allows it.

## Follow-ups found in M8

Found while verifying M8 (2026-11-28); none blocks M8 unless marked.

- The PostToolBatch context backstop logged "no assistant entry in the last 256 KiB" in 2 of 160 short `claude -p` runs (first tool batch, transcript not yet holding an assistant entry), which doctor then reports as hook errors for 7 days; treat a transcript with no assistant entry yet as silent, not as an error. Fixed: a short transcript with no assistant entry yet stays silent; M12 reads further back when the last entry exceeds the tail and logs a real failure to `hook.log`.
- Unprompted saves were never observed in one-shot Haiku runs with any memory text (M8 evidence, fd Engram); measure them in a long multi-turn session, where Engram's reminder hook fires, before relying on them. Measured on Opus 2026-11-28: the M8 task-close bullet suppressed them; see the proactive-saving follow-ups.
- Installs made before M8 are missing from the global record until `bushi install` runs again in them, so an uninstall elsewhere can report that no install remains and `--remove-engram` can treat itself as the last install.
- The `--remove-engram` plan line comes before the brew-path and hash checks, so a run can end in "kept" after a plan that said remove; the real-run restore line does not re-read the mode either. Fixed: M12 (the plan runs the removal's checks and reads the mode file).
- After a failed `claude plugin uninstall`, uninstall still removes `enabledPlugins.engram@engram` and restores the mode, leaving the plugin registered but disabled. Fixed: M12 (both stay while the plugin does; `extraKnownMarketplaces.engram` is still removed, since `known_marketplaces.json` resolves the marketplace).
- A missing `protocol-mode.json` at the last uninstall drops the record's previous mode without a message. Fixed: M12 (warning with the `engram setup` command).
- A `.claude.json` that `engram setup` created stays behind as `{}`, and `plugins/installed_plugins.json` with no plugins. Fixed: M12 (recorded in the manifest when setup creates them, deleted once they hold no data).
- Uninstall dry runs take no lock (as before M8), while fd Uninstall says they take it. Fixed: M12 (fd Uninstall corrected).

## Follow-ups found in M2

Found while verifying M2 (2026-11-27); none blocks M2.

- Hook identity includes the absolute binary path (M7, M10). An upgrade that moves the binary (new install prefix, versioned path) leaves Bushi's old `SessionStart` hook in `settings.json`; the existing-configuration warning reports it as a foreign hook, and uninstall never removes it. Fix with the stable invocation path, or recognize any `<path>/bushi hook <event>` command as Bushi's. Fixed: M7 recognizes any path; M10 stores the stable invocation path and a reinstall from a new path replaces the recorded hook instead of adding a second one.
- Uninstall deletes the user's `bushi/config.json` with the `bushi/` directory (Uninstall). Documented behavior, but it loses the user's thresholds and opt-outs; decide whether uninstall keeps it or reports it. Decided 2026-11-29: uninstall keeps deleting the directory, and since M12 its plan names it with what it holds.
- A failed install leaves an empty `bushi/lock` when `bushi/` already existed (for example a config file was there). Fixed: M12.
- The newer-schema config error does not name the file or the schema numbers. Fixed: M12.
- A write by another program landing between Bushi's re-read of a shared JSON file and its rename is lost; the re-read, compare and retry only covers changes before the compare.

## Follow-ups found in M3

- Milestone support (user decision 2026-11-28): build it first in skillkit's slicing skills (a versioned roadmap of milestones above task documents, each milestone re-forecast and sliced when it starts), then bring it to Bushi once Bushi is more mature. Not in M3 or M6.
- Add `work-unit-commits` to skillkit, then record its upstream commit in `internal/content/skills/PROVENANCE.md`.
- `.git` is a protected path: Claude Code prompts for (or, under `claude -p`, denies) the `.bushi/` exclude edit, and `permissions.allow` cannot pre-approve it. M3 made the step last and non-blocking; the fix belongs to `bushi task new` (M6), which must be checked live against the protected-path check. M6: the hooks and `bushi task new` make the edit as a Bushi process; checked live by the task-document-exclude scenario.
- Models write placeholders (`pending`, `(pending confirmation)`, `<start sha pending>`) in `slices` rows for slices not yet started; the task-document grammar (M6) should say what an unstarted slice records. M6: an unstarted row omits its start sha, and the validator rejects a placeholder.
- Rendered prompt joins some bullets on one line ("...unless the user asks.- The slice budget is..."); present on main too.
- Bushi's skill descriptions were shortened to fit the start-up budget (2026-11-28); shorten the upstream skillkit descriptions of `slice-plan` and `slice-diff` the same way, so a manual pull keeps them short.

## Follow-ups found in M5

Found while verifying M5 (2026-11-28); none blocks M5.

- The local-scope Context7 check looks up `.claude.json` `projects` by doctor's working directory; a verification run outside a git repository did not report a local entry, so check how Claude Code keys `projects` (working directory, git root, symlinked paths) and look up the same key. Fixed: M12 (main repository root with symlinks resolved, probed with Claude Code 2.1.332; the submodule key is assumed, see the M12 follow-ups).
- With `CLAUDE_CONFIG_DIR` pointing at a regular file, the context7 and foreign-hooks lines drop out of the report (the manifest line still fails).
- `doctor.Run` never returns an error today, so exit 2 is reachable only through bad usage.
- Allow rules in the legacy `Bash(cmd:*)` form are not reported as shadowed (outside the narrow definition chosen in M5).

## Follow-ups found in M6

Found while verifying M6 (2026-11-28).

- Risk check from a Stop hook (M7): run `risk.Classify` on the changed paths and block with a reason when a raised item is missing from the Risk line, or a non-empty diff has none (Risk line present in 10/20 small Haiku runs, 12/20 on the old text).
- Explorer mapping (M7): neither the generic mapping trigger nor the restored M4 recap made Haiku launch `bushi-explorer` (0/20 each); a `PostToolBatch` hook could count read-only lookups before the first edit. Test it with a harder fixture than testdata/scenarios/routing-explorer-bugfix.md (40+ files, no single grep finds the cause), which one grep solves today. Superseded 2026-12-12 (analysis `.bushi/analysis/point-1-delegation.md` D1): the mapping trigger is gone, mapping is a judgment (launch `bushi-explorer` only to sweep many files or directories for a conclusion), the lookup counter is dropped, and the explorer's own efficiency is tested by the forced-explorer trial in docs/trials/aa-run.md Amendment 4.
- `bushi task new` asks for approval once per large task in default mode (no allow rule); hand-written documents work (18/20 vs 19/20 on the old text). Document "don't ask again" in the user docs.
- Haiku writes a valid task document first time (0 validator blocks in 40 runs), so the block-then-repair path is only probed (a block reaches the model), not observed in a natural run.
- The uninstall downgrade probe (new install, then an older binary) is checked by hand but not pinned by a test. Fixed: M14 (a manifest or global record with a newer schema makes uninstall refuse with "upgrade bushi" and change no file, pinned by a test).
- A hand-written Bushi-shaped PostToolUse hook is reported foreign and kept, without the timeout. Fixed: M14 (install takes over a hook entry whose every command is a Bushi hook command, adding the timeout and recording the hand-written entry for uninstall to restore; an entry that also runs another command stays foreign).
- Earlier task documents in this repository predate the grammar (no `## Scope` or `## Notes`) and fail `bushi task check`.
- Hook errors are silent: no Bushi log yet (M7).

## Follow-ups found in M14

Found while verifying M14 (2026-11-29).

- A hand-written hook entry that runs `bushi hook post-tool-use` from another bushi path (an old install, a moved binary) is neither taken over nor reported: install adds its own entry beside it, so the hook runs twice, once from a path that may not exist, and doctor reports `foreign-hooks` and `hook-path` as ok.
- Two identical hand-written Bushi-shaped hook entries make the first `bushi install` exit 1 with "settings.hooks.PostToolUse does not hold what was written" after it has already changed settings.json; uninstall then does not return the original file.
- `bushi upgrade` saying "nothing to upgrade" with a stale brew tap clone was seen with bushi 0.2.0; 01ff5bf and 4608ded (in v0.3.0) refresh the tap first and fail on a failed `brew update`, and it was not reproduced on v0.3.0 or later. Reopen it with the version and output if it is seen again.

## Follow-ups found in M12

Found while building and reviewing M12 (2026-11-29), including a trial of Bushi in a separate config directory.

- Context backstop: calibrate `contextBackstopTokensK` against the model's window (the hook does not receive the window size; a 1M window makes the 150K default fire at 15%), and decide whether the backstop instruction hands off to `bushi-writer` (taskdoc template) or asks for a new session. Addressed: M13 (context zones read the effective auto-compact window and grade usage against it); the absolute floor kept the 150K default until 2026-12-06, when an unset backstop started following the known window.
- `bushi task status` "next:" follows the order of `## Tasks`, not the `slices` rows; derive it from the slice order. Fixed: M13.
- The Context7 local-scope check assumes Claude Code keys a submodule by `git rev-parse --show-toplevel`; probe it (worst case: doctor misses the warning there).
- Proactive Engram saving: the trial saved technical discoveries with a type and topic key, but never user decisions or preferences, nor root causes found in passing, although the memory rules name them; topic keys mixed prefixes. Decide whether the rule needs wording or whether the task document Log is enough for task-scoped decisions.
- The task-document size warning says "run bushi task compact <name>", but the command takes a path (`bushi task compact <name>` exits 2 with "no such file or directory"). Fixed: M13 (`bushi task compact` takes a name or a path).
- The size hook reported 464 changed lines for a slice whose real size was 342: the installed hooks ran bushi 0.2.0, which predates the per-slice measurement (0deaebe, M12), so they measured from the previous slice's start (b29d9d6..a19037d is 464). Resolved when M12 is released.
- Default permission mode: install could set `permissions.defaultMode` to `bypassPermissions` (with `skipDangerousModePermissionPrompt`) by default, since a separate config directory does not inherit the default instance's setting; this reverses "Bushi never sets permissions.defaultMode" and needs an opt-out, the doctor finding and a security note (ask guards still prompt in every mode). Fixed: M14 (user decision: the default stays unset; `bushi install --permission-mode <mode>` opts in, sets only `permissions.defaultMode`, is kept by later installs and restored by uninstall).
- Engram's `SessionStart` "Recent User Prompts" shows one instance the other instance's prompts (shared Engram database by design). Low priority: filter them only if an instance acts on a prompt meant for the other. Addressed: M13 (the announcer names the instance and warns that recent prompts may belong to another one).
- Per-commit steps: `bushi-work-unit-commits` ran for 4 of 10 work-unit commits and the secret review shows on 2 of 10; decide whether a hook should carry them. Fixed: M13 (a `PreToolUse` commit hook checks every commit; the skill reads as standing rules).
- A probe that fetched (`claude plugin marketplace add owner/repo`) cloned over SSH with the user's agent, against the remote-work rule; add guidance for probes that fetch (HTTPS or `GIT_SSH_COMMAND=false` up front).
- The verifier for high-risk deliveries may wait for the feature's end without a bound (six high-risk tasks over eight chained slices); bound it, for example before publishing a chain or every few high-risk slices. Fixed: M13 (Stop blocks once at three unverified high-risk commits; push and PR creation are denied while any is unverified; a `Risk:` trailer declares each commit's items).
- The base-versus-change differential was skipped without a stated exception in four tasks, and one slice edited code before observing RED; "sibling command" is unclear for doctor and uninstall changes.
- The trial instance lacked skillkit's `verify-before-pr` and `pr-description`, needed when the chain's pull requests are prepared.
- From the M12 verification (pre-existing, each needs a decision): a failed `brew update` in `bushi upgrade` prints "nothing to upgrade" and exits 0; engram is reported current with no note when GitHub has a newer release but the tap still lags after the refresh; after a failed plugin uninstall the `--no-engram` retirement drops the manifest's Engram state, so a later uninstall never retries the kept plugin and the recorded previous mode has no Bushi path back. Fixed: M13 (S13-S15).

## Follow-ups found in M7

Found while building and verifying M7 (2026-11-28).

- Explorer mapping (user decision 2026-11-28, moved out of M7): build the harder fixture (40+ files, no single grep finds the cause) and its baseline first; build the `PostToolBatch` lookup counter only if the baseline shows a measured cost. The heuristics stay heuristics (fd Thresholds) until then. Superseded 2026-12-12 (D1 above): no lookup counter; the trial's new fixture replaces the harder fixture.
- Size hook does not prevent an oversized commit: on a splittable case (two independent packages, 66 lines against a budget of 40), 0/12 runs split; every run committed first, got the report, and asked the user whether to split or record an exception. A `PreToolUse` check on `git commit` measuring the staged diff is one option. Fixed: M13 (the commit hook denies a commit that takes the slice over budget).
- `bushi task compact`: a rerun after a failed document write duplicates the archived entries; the validator does not check that the archived range matches the gap. Fixed: M14.
- A malformed Bushi config makes `bushi task check`, `task status` and the hooks fall back to the default limits silently (`doctor` and `install` report it). Fixed: M12.
- A hand-written schema-1 config with the M7 keys gets "unknown field" instead of "upgrade bushi" from an older binary. Fixed: M14 for binaries from M14 on (a released binary cannot change): a key newer than the declared schema is rejected with the schema to set, and an unknown key's error names upgrading bushi.
- A Stop block makes the short Risk reply the last `claude -p` result instead of the closing report.
- The Stop fingerprint (`git diff --binary <base>` plus every untracked file's hash, at each Stop and SessionStart) took 0.9 s on 3,000 changed and 2,000 untracked files (about 20 MB); it grows with the diff and fails open past the 5 s timeout. Measure it on a real large repository before installing Bushi in a daily config directory; a cheaper fingerprint (numstat plus untracked sizes and mtimes) is the likely fix. Fixed: M14, with `git diff --raw` instead of numstat, which diffs every changed file and measured as costly as the full diff (0.40 s against 0.36 s); on 3,000 changed and 2,000 untracked files (32 MB) the fingerprint went from 469 ms to 132 ms (best of 5, same machine).
- Scenario harness: `claude -p` subagents are denied compound Bash commands not in `--allowedTools` (no permission prompt for async agents); list the read-only helpers the writer uses.
- Desktop-app absolute paths for hook commands (fd Hooks, still open); hook identity after a moved binary stays with M10.
