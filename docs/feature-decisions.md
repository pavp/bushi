# Feature decisions (phase 1)

One entry per base-project feature: keep, simplify, or drop, and why. Source analyses are kept locally in `docs/analysis/` (not versioned).

## Dropped up front

| Feature | Decision | Reason |
|---|---|---|
| Review/receipt lifecycle | Drop | User decision. Coupled code to cut first: `filecoord`/`statecoord` lock primitive, dual-review agents installer, Claude hooks table. |
| Telemetry | Drop | User decision. Its hooks share the table with the review lifecycle's in `agenthooks/claude.go`. |

## Working instructions (orchestrator + workflow routing)

Status: decided. Analyses (local): `docs/analysis/working-instructions-rules.md`, `task-document-design.md`, `slicing-decision-review.md`, `skills-source-review.md`, `working-instructions-joint-review.md`.

### Scope and process

- Orchestrator and workflow routing are one feature. The base project's branded names are not used.
- Changes to this feature are reviewed by an independent agent before they are adopted.

### Delivery to the main session and to subagents

- Channel: one output style rendered by Bushi that composes persona and working instructions, without `keep-coding-instructions` (no effect on the default short prompt). `~/.claude/CLAUDE.md` reaches subagents; SessionStart `additionalContext` is capped at 10,000 characters. A SessionStart check warns when the effective output style is not Bushi's (a project `outputStyle`, `/config` or another plugin's forced style can displace it). Style changes apply from the next session.
- System prompt: Bushi keeps Claude Code's default (the shorter prompt on newer models) and never sets `CLAUDE_CODE_SIMPLE_SYSTEM_PROMPT`. Spike 2026-11-27 (Claude Code 2.1.332, `claude -p`, Haiku 5.5, isolated config dir): short prompt 23,741 start-up tokens; forcing the full prompt adds about 12K (mostly longer tool descriptions), of which the built-in coding section is about 1K; no working-instructions rule depends on it. Absolute numbers include two plugins the organization's remote settings enable in every config directory, so they are not a Bushi-only baseline (ADR 0005); deltas between modes hold.
- The output style states, in Bushi's own words (about 450 tokens), the built-in guidance Bushi needs that the short prompt lacks: minimal code (no speculative abstractions, impossible-case handling or compatibility shims; delete unused code); comments only for a non-obvious why, never task references; no injection-class vulnerabilities; UI changes exercised in a browser or reported as unverified; care with destructive actions (inspect unfamiliar state first, prefer a reversible step, never bypass checks such as `--no-verify`, review staged files for secrets, an upload publishes content); output without emojis, with `file_path:line` references and a short note before tool work. Before writing it, dump the short prompt's Harness and Session-specific guidance sections to avoid duplicating them. Spike 2026-11-27 (Claude Code 2.1.332, `claude -p`, Haiku 5.5, isolated config dir, no Bushi): the model refuses to quote its system prompt verbatim, so the dump is a paraphrased rule inventory. The short prompt already covers `file_path:line` references, faithful reporting, confirming hard-to-reverse or outward-facing actions, inspecting a target before deleting or overwriting it, uploads publishing content, not committing `.env` or credential files, and branching before committing on the default branch; it has nothing on emojis, comments, minimal code, injection, UI verification in a browser, a note before tool work, bypassing checks, or preferring a reversible step. The guidance ships only the missing rules. The minimal-code, comment and security lines also go in the `bushi-writer` body. These rules join the phase 2 behavioral scenarios.
- Subagents do not receive the working instructions. Bushi ships its own agent definitions with the static role contract:
  - writer: refuses edits outside its edit surfaces, test discipline, scratch outside the worktree, no git or repo-wide tools, preserves unrelated changes, reports each verification command with its observed result, returns questions to the parent, never edits the task document, English artifacts, no Agent tool;
  - explorer: no Edit/Write tools and no source edits by contract (Bash can still change files), handoff of about 2K tokens with path:line evidence, verified vs assumed;
  - verifier: no Edit/Write tools and no source edits by contract, one verdict per spec item (extended in Subagents).
- The delegation prompt carries only per-launch data: task document path with task and spec IDs, edit surfaces, verification commands and runner, known failures, helpers and invariants to reuse, baseline commit, skills to load (see Skill loading). The parent instructions name the Bushi agent types.

### Autonomy and risk

- The agent creates the task document and commits work units on a feature branch without asking; never pushes or opens PRs.
- Commit and pull request attribution is off by default: install sets `settings.json` `attribution` to `false` (hides the commit trailer, the PR text and the session link; requires Claude Code 2.1.281, below the supported minimum). A user's own `attribution` value is foreign: kept and reported. Decided by the user 2026-11-27.
- Risk gate: the agent's self-declared risk line is kept. A `bushi risk` command, run before the risk line is written, checks the diff paths against a narrow list (migrations, auth, CI, dependency manifests) and can raise the risk, never lower it. M6 ships it as a manual and CI command; the prompt does not ask the agent to run it (Haiku never did in 20 runs, and in default mode each call would ask for approval, since Bushi installs no allow rules and a name rule misses an absolute-path call). M7 runs the same check from a Stop hook (user decision 2026-11-28, after Fable).
- Added rules: state where a failure originated (the change, the base, or the environment); only change-caused findings block; record the reason for delegating a task in a Log entry that references the task.

### Task document

- Generated by `bushi task new` at `.bushi/tasks/<name>.md`; `.bushi/` is excluded through `.git/info/exclude` (a commit cannot carry its own hash, and the document is not product code). Validated by the same validator in two front ends (M6): `bushi task check [<path>]` prints findings on stderr and exits 1 on errors (for people and Bash); the PostToolUse hook (`bushi hook post-tool-use`) always exits 0 with one JSON object, `decision: "block"` with a self-sufficient `reason` for errors and `additionalContext` for warnings. The block cannot undo the write; it hands the reason to the agent. The hook, the announcer and `bushi task new` add `.bushi/` to `info/exclude` themselves, since a Bushi process is outside Claude Code's protected-path check on `.git`.
- A SessionStart hook announces the active task document for the current branch, or for the feature branch of a chain slice branch (`<branch>-<n>-<slug>`), and runs the validator, so a fresh or compacted session knows it exists. Sessions started with `--agent` get no announcement.
- The validator hook keeps a copy of each valid task document under `<git common dir>/bushi/tasks/` (`.bushi/` is excluded from git, so `git worktree remove` or `git clean -fdx` deletes it silently); the SessionStart announcer reports a missing document and its copy. Shipped in M7: the validator hook and `bushi task new` write the copy (the hook does not fire on Bushi's own writes), the announcer prints the restore command, and `bushi task status` shows whether the copy is up to date.
- One lowercase frontmatter, the only store of task state: `task`, `branch`, `base` (branch name), `base-commit` (sha), `test`, `created`, `budget` (number or `exception`), `budget-source`, `forecast`, `delivery` (`stacked` or `chain`, empty until needed), and `slices` (list of number, name, tasks, start sha). Validator, size hook, skill text and their Go test use this one grammar.
- Body: closed set of `##` sections (Specs, Scope, Tasks, Notes, Log) with free `###` subsections only inside `## Notes`; no stored status (derived by `bushi task status`); `[x]` requires a commit hash (`uncommitted` is not accepted); no sub-bullets under task lines; the agent runs `bushi task compact` after a size warning (never the hook); it moves Log entries L2 to the tenth-last into `.bushi/tasks/archive/<name>.md` (outside the validator's glob), writes the archive before the document, records `L2-L<n> are archived in ...` under L1 (the validator accepts the numbering gap only with that line) and refreshes the backup copy.

### Delivery and slicing

- No delivery strategies in the prompt. The instructions trigger a skill at three moments of a large task: before coding `bushi-slice-plan` (shows the plan and stops when over budget; the user can override the budget there, for example "budget 800"); before each work-unit commit `bushi-work-unit-commits`; when the current slice exceeds the budget `bushi-slice-diff` (plan-only mid-task: no branches, push or PRs unless the user asks).
- The budget is never asked: it is the user's explicit number or the configured default. For an indivisible unit the agent writes `budget: exception` with the reason in the Log. Delivery (stacked or chain) is asked only when the user wants to deliver.
- Size hook: PostToolUse on git commands, fires on HEAD change, picks the task document whose `branch` matches, measures the current slice (`git diff --numstat -M <slice-start>..HEAD`; binaries, lockfiles, snapshots, generated paths and `.bushi/` skipped), reports once per slice through `additionalContext`; silent on `budget: exception`.
- Kept rules: a unit whose risk line names an item gets its own commit; never shrink a diff to fit the budget (no dropped tests, comments or blank lines, no artificial splits); the budget is a ceiling, never an exact-count gate; the last slice closes the task. If a skill is missing: itemized forecast, default budget, slices that build alone. The skills hold the kept rules in their own words (pinned by a Go test); the prompt keeps only the three triggers and the missing-skill fallback.
- Skill source: Bushi ships its own copies with distinct names (`bushi-slice-plan`, `bushi-slice-diff`, `bushi-work-unit-commits`). The installer only manages paths it owns and never touches `~/.agents/skills`. A provenance file records upstream repo, path, version and commit per skill (start: skillkit v1.8.1 @ fa2b26b). Generic improvements go to skillkit first, then are pulled manually. Bushi-only behavior stays in bounded sections. Not allowed to diverge: line-counting rule, forecast method, slices that build alone, no shrinking to fit, stacked/chain vocabulary (pinned by a Go test). `work-unit-commits` will also be added to skillkit.

### Thresholds

- All numeric thresholds live in one Bushi config and are rendered from it into the prompt, the skill copies and the hooks. Precedence: task frontmatter, then config, then the built-in default.
- Config format (user decision 2026-11-27): JSON at `<config dir>/bushi/config.json`, read with the standard library, with a `schema` field (an older binary refuses a newer schema), `thresholds` (each optional, at least 1) and `optOuts` (known names only). Bushi writes it only when something differs from the defaults. Anything Bushi cannot fully understand (malformed JSON, unknown keys, out-of-range values) fails install before any write, as for `settings.json`. Because unknown keys are errors, every milestone that adds a config key or opt-out name (M4, M9) bumps the config `schema` (M6 added none; M7 added `taskDocTokensK` 6, `taskLogEntries` 30 and `taskNotesLines` 60 for warnings W1-W3, schema 2); otherwise an older binary reports an unknown key instead of "upgrade bushi".
- Investigation budget (3 calls, ~10K tokens, ~5 sequential lookups), explorer handoff (~2K tokens) and the inline-write floor (~100 lines) stay in the prompt as heuristics, not limits. The slice budget (default 400) is used by `bushi-slice-plan` and the size hook.
- Context backstop (~150K): a hook. Hook input has no context usage field (only `transcript_path`; `context_window` is a status line field), so the hook sums `input_tokens + cache_creation_input_tokens + cache_read_input_tokens` of the last assistant entry in the transcript, and stays silent when it cannot parse it (the transcript format is not a documented contract).
- Start-up budget (user decision 2026-11-27): Bushi's output style plus agent and skill descriptions may add at most 7,500 measured start-up tokens per session. M1 measured +7,057 (Claude Code 2.1.332, Haiku, isolated config dir) against 5,712 estimated by characters / 4; the Go test enforces the budget as 6,070 estimated tokens using that ratio. A new rule must displace another; re-measure when the ratio is in doubt. Skill descriptions count since M3 (user decision 2026-11-28). After M3, measured +7,635 median (2026-11-28, Claude Code 2.1.332, Haiku, 4 runs each side) against 6,040 estimated, ratio 1.264, over the budget; the Go test now uses 1.27 (5,900 estimated) and the skill descriptions were shortened to fit. The skill listing seems to add a fixed cost per entry, so re-measure whenever a skill or agent is added.
- Total start-up context (user decision 2026-11-28): the 7,500 budget above is a hard gate only for text Bushi authors (output style, agent and skill descriptions), checked by the Go test. Everything else Bushi causes to be injected at session start (SessionStart hook output, MCP server instructions, Engram's injected context) is measured and reported as a total, never gated by a test, because Engram's share depends on each user's memory. Each milestone that adds a hook, an MCP server, a skill or an agent measures that total; the alert ceiling for hooks is set at M7, and for Engram at M8 against a populated memory. Hook ceiling (user decision 2026-11-28): 500 estimated tokens (characters / 4) of SessionStart `additionalContext` for a valid task document with every size and content warning and a missing-copy line, pinned by `TestSessionStartContextOfAValidDocumentStaysUnderTheCeiling` (313 at M7); an invalid document's report is an error state, capped by the 9,500-character field limit and pinned separately; `systemMessage` never enters context. Headroom comes from mechanisms: a hook that replaces a prompt rule removes that rule in the same change. Method: ADR 0005. Engram measured at M8 (2026-11-28, ADR 0005 method, `~/.claude-bushi`, slim mode, the populated `bushi` project memory, 4 interleaved Haiku runs per side, both sides with `--strict-mcp-config` and context7): first-request input 63,448 (median) with the engram MCP server and plugin against 60,664 without, about 2,790 tokens (23 tool schemas, server instructions and the plugin's SessionStart context, about 5,100 characters of it); the plugin caps its context at 16 KB (about 4,000 tokens). Engram alert ceiling (user decision 2026-11-28): 4,000 tokens of first-request input delta (ADR 0005 method, populated memory, medians), 2,790 at M8. It is not a test gate: every milestone that changes the pinned Engram version, its protocol mode, its plugin or its MCP server re-measures, and a delta above the ceiling, or within the 300-token drift of it, is recorded as a user decision before the milestone closes.
- All thresholds are marked "to calibrate", against behavioral scenarios (routing and delegation cases run on old and new instructions), not against startup-token measurements.

### Mechanisms and prompt fallbacks

- Until a mechanism ships, the prompt keeps the full rule it replaces; the reduced rule ships together with the mechanism. Build order of the mechanisms (task validator and SessionStart announcer, size hook, `bushi risk`, context hook, permission blocks for push/PR/destructive git/ssh/scp/rsync) is deferred to phases 2-3.

## Persona

Status: decided.

- One fixed neutral persona, no selector. It covers reply tone and register (warm, professional, no regional slang), reply language and teaching behavior. It ships as a section of the single Bushi output style. A regional voice can be added later as a small config option that swaps only that section; not built now.
- Reply language: the language of the user's latest own message; harness messages (task notifications, tool results, subagent reports, hook output, pasted content) never switch it, and subagent findings are translated before they reach the user.
- Not ported from the base persona: emphasis in capitals, and pushing back when the user asks for code without context (it conflicts with continuing authorized work without asking).
- No persona block in `~/.claude/CLAUDE.md`. The base block only points to the output style and repeats its rules; Explore, Plan and web-fetch skip CLAUDE.md, and conversational rules (short replies, one question then wait) are wrong for subagents, whose reader is the parent. A displaced output style is handled by the planned SessionStart warning, not by a fallback.

### Composition with the working instructions

- Each rule is stated once in the output style. The artifact-language rule (generated artifacts in English unless the user or the project convention says otherwise) lives in the working instructions, not in the persona section, so swapping the persona cannot drop it. The one-question-at-a-time rule is also stated once.
- Non-Bushi writer subagents get the artifact-language rule through one line the parent adds to the delegation prompt; Bushi agents carry it in their role contract.

## Skills

Status: decided.

- Bushi ships only the skills its own workflow invokes: `bushi-slice-plan`, `bushi-slice-diff`, `bushi-work-unit-commits` (see Delivery and slicing). Generic skills (testing, skill authoring, docs, comments, review) are not shipped; the user installs them if wanted.
- Dropped base skills: the review-lifecycle defect workflow, the base benchmark, the single-runtime delegation skill, and the base project's own contribution skills (PR, issue creation, issue triage). The base `work-unit-commits` and `chained-pr` are replaced by the Bushi copies.
- `bushi-work-unit-commits` keeps two base rules: Conventional Commit messages, and branch first when on the default branch.
- The base dual-review skill is dropped (see Subagents) and the base registry skill is dropped (see Skill loading).
- No shared reference files are shipped. The static part of the base verification method (own probes, one verdict per spec item, evidence by change kind) goes into the verifier agent definition; the other shared references are review-lifecycle or orchestrator contracts already covered by other decisions. A skill's own `references/` files are part of that skill, not shared references.
- Bushi is unaware of other skill libraries: no precedence rule and no mention of them in its instructions. The `bushi-*` copies reference only each other; a Go test fails on a reference to a skill name without the `bushi-` prefix. The user changes Bushi's behavior through `CLAUDE.md`, which Claude Code delivers as instructions that override defaults; a conflicting skill trigger there is the user's choice.
- Installed under `<config dir>/skills/`. Ownership is the install manifest, not a name glob: retired or renamed Bushi skills are removed from the manifest. The installer never touches `~/.agents/skills` or skills it does not own; when installing into a directory with same-purpose skills it only warns. Testing uses an isolated `CLAUDE_CONFIG_DIR` (ADR 0003), where the user's `~/.claude` skills and `CLAUDE.md` are not loaded.

## Skill loading (base skill registry)

Status: decided. The base per-prompt registry hook, the project `.atl/` index, its skill and its orchestrator sections are dropped for Claude Code; the approach is kept as a core contract.

- The parent lists the skills a delegated task needs under `## Skills to load`; the subagent loads them before task work. The section name is core and pinned by a test; the "load before work" sentence lives in the writer role contract.
- Entries are runtime skill references copied verbatim from what the runtime lists, never shortened (plugin skills are namespaced). Each adapter declares its reference form: `native` (Claude Code and OpenCode: the native skill tool identifier) or `indexed-path` (exact `SKILL.md` paths from an adapter-owned index). The index is built with the first adapter that declares `indexed-path`.
- Selection: only skills matching the delegated task's own files and actions, never a fixed set; no numeric cap; the section is omitted when none match.
- The writer keeps the Skill tool and `CLAUDE.md` (no `omitClaudeMd`) and reports `Skills: loaded [...]; unavailable [...]`; an unavailable skill is reported, never searched for on disk. Explorer and verifier have no Skill tool, and their contracts say skill loading does not apply. No `skills:` preload.
- Lost versus the base: skills only in directories Claude Code does not load (for example `~/.copilot/skills`, or `~/.agents/skills` entries not linked into the config directory).
- Docs check 2026-11-27: subagents can invoke unlisted user, project and plugin skills through the Skill tool (sub-agents, `skills` field); `disable-model-invocation` skills are not model-invocable, so the workflow skills must not set it. Phase 2 smoke test: the writer sees the listing and loads a named skill. Unverified: native subagent skill loading on other runtimes, and `context: fork` skills inside a writer without the Agent tool.

## Subagents

Status: decided.

- Native agents: `bushi-writer`, `bushi-explorer`, `bushi-verifier` only, under `<config dir>/agents/`. Dropped: the review-lifecycle lenses and refuter, and the user-invoked dual-review skill with its two judges and fix agent (not invoked by the workflow).
- The verifier absorbs what the dual review added: an immutable target (baseline commit..HEAD), a causal disposition per finding (introduced, pre-existing, unknown), a precision gate, two severities (blocking, info), no writer self-report as evidence, and one defect sweep beyond the specs only when launched for a high-risk item. No second judge: proving the origin of a defect filters false positives at half the cost.
- Frontmatter: only `name`, `description` (one line), and tools. Writer: `disallowedTools: Agent` (keeps Skill and MCP tools). Explorer and verifier: `tools: Read, Glob, Grep, Bash`. Not set: `permissionMode` (ignored under acceptEdits/auto/bypass, otherwise overrides the user's mode), `isolation` (a worktree branches from the default branch, not the parent's HEAD), `memory` (enables Read/Write/Edit and keeps state across sessions), `background` (already the default), `maxTurns` (truncates to a partial result), `omitClaudeMd`, `skills`, `mcpServers`, `hooks`.
- Agent bodies replace the subagent system prompt, so each is self-sufficient: artifact language, failure origin, and the remote-operation boundary are stated in each.
- Model and effort: fields omitted by default, so agents inherit the session model or `CLAUDE_CODE_SUBAGENT_MODEL` (writing `model: inherit` would override that variable). Optional per-adapter, per-agent override in the Bushi config; a pinned model requires an explicit effort when the model supports effort (the session effort does not carry over to another model). See Model and effort override. A verifier on the writer's model shares its blind spots; the override is documented for that case.
- Ownership: the install manifest stores a content hash per file; no separate ledger. Edited or foreign files are never overwritten and never skipped silently (the instructions name these agents). Collisions are detected by the frontmatter `name`, including a project-level agent of the same name shadowing Bushi's, reported by the SessionStart check.
- Bushi hooks also fire inside subagents; the task validator and size hook read `agent_type` to decide whether to act.
- Adapters: core owns each role-contract body and abstract capabilities (edit, run, skills, no delegation); the adapter renders format, tool names and directory.
- Docs check 2026-11-27: `permissionMode` is ignored when the main conversation is in `bypassPermissions`, `acceptEdits` or auto (sub-agents, permission modes), and plan mode's blocks are not to be relied on, so there is no hard read-only enforcement; read-only stays a tool list plus prompt rule. An effort the model does not support falls back to the highest supported level at or below it (model-config). Unverified: whether other runtimes scan agent subfolders.

## Hooks

Status: decided.

- All base hooks are dropped (review stop hook, telemetry, registry refresh), together with the base uninstaller's exact-command list for them. Bushi never removes hooks it does not own; foreign hooks are reported by the generic existing-configuration check (see Install pipeline).
- Entries go in the user `settings.json` of the config directory, each running `<absolute path>/bushi hook <event>`:
  - `SessionStart`, no matcher (a source list would miss `fork`), branching on `source`: announces the active task document and runs the validator; warns when the effective output style is not Bushi's and when a project agent shadows a Bushi agent.
  - `PostToolUse` `Write|Edit`, path filter in Go: task document validator.
  - `PostToolUse` `Bash` with `if: "Bash(git *)"`: size hook.
  - `Stop` (M7): checks the final reply's Risk line against `risk.Classify` on the changed paths, once per change of the work's fingerprint (seeded at `SessionStart`); `decision: "block"` only when a raised item is missing from the line; a missing line with nothing raised is a user-only `systemMessage`, since Stop `additionalContext` makes Claude reply once more (observed 2026-11-28); silent on `stop_hook_active`, in subagents and with background tasks.
  - `PostToolBatch`: context backstop; it catches crossings inside a long turn. Fallback to `UserPromptSubmit` if phase 2 measures the per-batch process cost as too high (measured 2026-11-27 on the walking skeleton: no fallback needed, see phase 2 checks).
- All entries are synchronous (async output arrives a turn late and carries no decision). Timeouts: 5 s for tool events, 10 s for `SessionStart` (the default is 600 s).
- Output: always exit 0 with one JSON object on stdout. Validator: `decision: "block"` with `reason` for errors, `additionalContext` for warnings. Size hook and backstop: `additionalContext`, worded as facts. `SessionStart`: `additionalContext` for the task announcement and validation, `systemMessage` for warnings meant for the user; each field under 10,000 characters.
- Fail-open: an internal error exits 0 with empty stdout and writes to a Bushi log (`<config dir>/bushi/hook.log`, one line per error or panic, capped at 64 KiB with one rotated copy; `bushi doctor` warns about errors from the last 7 days). Validation findings are not internal errors. `bushi task check`, `bushi task status` and `SessionStart` run the same validator, which covers documents written through Bash (PostToolUse does not fire for them).
- State: the size hook keeps the last HEAD and the warned `(slice-start, budget)` pairs under `$(git rev-parse --git-dir)/bushi/`, written atomically (PostToolUse runs concurrently for parallel calls). The backstop keeps state per `session_id` under the config directory, warns once per crossing, and re-arms on `SessionStart` `compact`/`clear` or when usage drops below the threshold.
- Subagents (`agent_type`): `SessionStart` checks, size hook and backstop run in the main thread only (git belongs to the parent; a subagent's `transcript_path` is the parent's: observed on `PreToolUse`, `PostToolBatch` and `SubagentStart` inside a subagent; its own transcript, `<session dir>/subagents/agent-<agent_id>.jsonl`, arrives as `agent_transcript_path` only at `SubagentStop`). The validator runs in the main thread and in `bushi-writer`.
- The effective output style is not in any hook input: the check re-implements settings precedence (user, project, local, managed) and is best-effort.
- Ownership: the manifest records each entry's command and a hash. Uninstall removes entries whose command matches and reports, instead of removing, an edited entry. User hooks are never touched.
- Limits: `disableAllHooks` at a higher level, or `allowManagedHooksOnly`, silences Bushi (reported by `bushi doctor`); project hooks merge with Bushi's; a moved binary fails without blocking. Hook commands store the stable invocation path (for brew, the prefix `bin` symlink), never the symlink-resolved one, so an upgrade outside Bushi does not break them (see Upgrade).
- Core vs adapter: core owns the checks (validator, slice measure, usage threshold, state) and returns a neutral result `{errors, warnings, context}`; the adapter owns event names, matchers, stdin parsing, output encoding, the settings merge and transcript parsing.
- Push, PR, destructive git, ssh/scp/rsync: `permissions.ask` rules, not hooks (`if` is best-effort); decided with the permissions feature.
- Docs check 2026-11-27: settings `env` reaches hook processes (settings-reference `env`: "every session and its subprocesses"; hooks: a hook inherits the parent environment); the transcript is written asynchronously and may lag the current turn, so the backstop reads at most the previous turn's usage. Smoke test 2026-11-27 (Claude Code 2.1.332, `claude -p`, hooks dumping stdin): `PostToolBatch` fires inside subagents with `agent_id` and `agent_type`, once per batch (two parallel Bash calls gave one event listing both in `tool_calls`). Walking skeleton 2026-11-27 (macOS arm64, 4.3 MB binary): `bushi hook session-start` takes 3.6-4.3 ms per run against 1.6-1.7 ms for `/usr/bin/true`, and 21 ms inside Claude Code 2.1.332 (debug log). Still open: absolute paths under a Desktop app launch.

## Permissions

Status: decided.

- Bushi never sets `permissions.defaultMode`; the user chooses it. In an isolated config directory the mode starts as `default` unless the user sets another.
- Guards are `permissions.ask` rules in the user settings of the config directory. Per the docs (checked 2026-11-27: permission-modes, permissions) they prompt in every mode, including `bypassPermissions` and auto, and deny under `dontAsk` or where nobody can answer (`claude -p` without a mode starts in Manual mode and denies calls needing approval). No PreToolUse hook.
- Rules (they guard against accidents; they are not a security boundary, since forms like `sh -c '...'` or `/usr/bin/git push` are not matched):
  - `Bash(git push *)`, `Bash(git -C * push *)`
  - `Bash(git reset --hard *)`, `Bash(git -C * reset --hard *)`
  - `Bash(git clean *)`, `Bash(git -C * clean *)`
  - `Bash(git branch -D *)`, `Bash(git -C * branch -D *)`
  - `Bash(git checkout -- *)`, `Bash(git restore *)`
  - `Bash(gh pr create *)`, `Bash(gh pr merge *)`
  - `Bash(ssh *)`, `Bash(scp *)`, `Bash(sftp *)`, `Bash(rsync *)`
- Precedence: deny, then ask, then allow; rule lists merge across settings files, so a user or project allow cannot silence a Bushi ask rule, and a user deny still wins.
- Ownership: each rule is recorded in the install manifest; a rule the user already had is not claimed, so uninstall never removes it.
- A Bushi rule the user deletes is added back on the next install: guards are not removable (decided 2026-11-28, M4). A user allow cannot silence an ask and a deny blocks outright, so an exit, if one is ever needed, is a new opt-out in the Bushi config, not a remembered removal.
- Secret and destructive-path denies (from the base list) are seeded only when `deny` is absent, with home-anchored paths (`~/.ssh/*`, `~/.aws/credentials`, ...); bare paths are relative to the working directory and protect nothing in `$HOME`.
- Seeded list (decided 2026-11-28, M4: the base's 24 rules as they are, gentle-ai `internal/components/permissions/inject.go` @ `d64b1c1`, without its `defaultMode`): `Bash(rm -rf /)`, `Bash(sudo rm -rf /)`, `Bash(rm -rf ~)`, `Bash(sudo rm -rf ~)`, and `Read` plus `Edit` of `.env`, `.env.*`, `~/.ssh/**`, `~/.credentials/**`, `~/Library/Keychains/**`, `~/.aws/credentials`, `~/.config/gh/hosts.yml`, `**/*.pem`, `**/*.key`, `**/secrets/*`. The cwd-relative ones protect the project's own secrets on purpose, so `bushi doctor` must not report them. A deny has no exception: `.env.*` also blocks templates such as `.env.example`, accepted because a narrower list (`.env.local`, `.env.*.local`) would leave `.env.production` and similar files unprotected. An existing `deny`, even `[]`, gets no seeds, and a seed the user removes is not added back. No seed overlaps an ask rule (a deny would turn the prompt into a block). Read/Edit denies also cover recognized Bash file commands but not `grep -r` or scripts; the sandbox `filesystem.denyRead` option is documented as opt-in.
- The remote-operation rule (no ambient SSH, credentials or remote sessions without explicit authorization) stays in the prompt, without the claim that automation modes suppress prompts.
- `bushi doctor` reports missing Bushi rules (a fail), user allows shadowed by Bushi asks (an allow equal to an ask rule, or a wildcard-free Bash command an ask rule covers), and `dontAsk` or headless sessions (where ask means deny). It does not report the cwd-relative deny seeds, which are intentional (amended 2026-11-28, M5).
- Core vs adapter: core owns the abstract guard list (publish, destructive git, remote, secret paths) and ownership; the adapter renders the syntax (Claude ask/deny arrays, OpenCode last-match-wins patterns).
- Docs check 2026-11-27: a background subagent's prompt surfaces in the main session; "don't ask again" saves an allow rule and rules evaluate deny, then ask, then allow, so it cannot silence an ask rule. Smoke test 2026-11-27 (Claude Code 2.1.332, `claude -p`): an ask rule `Bash(echo bushi-ask*)` denied the matching call under `bypassPermissions`, `default` and `acceptEdits`, while a command matching no rule ran under `bypassPermissions`. The interactive prompt itself was not exercised.

## Engram (persistent memory)

Status: decided, with a behavioral check pending (see the last bullet).

- Bushi uses Engram by default, fully integrated. Installation is transparent, with no confirmation prompt.
- Install: `bushi install` reuses an existing `engram` on PATH without replacing or upgrading it. Otherwise brew when present, else a release download with a mandatory checksum, failing closed. Version floor 1.4.0 (clean `X.Y.Z`); below it, warn and point to `bushi upgrade`. `bushi upgrade` always upgrades Engram (see Upgrade). Then `engram setup claude-code --protocol=slim --allow-memory-writes` with stdin detached; it installs or updates the official plugin, which registers the MCP server. Any Engram failure is a warning and never fails the Bushi install.
- Bushi itself never writes or edits `mcpServers.engram`: `engram setup` registers it as a direct user entry through the `claude` CLI, and current plugins (0.1.28) ship no MCP server of their own. `bushi doctor` reports a duplicate registration: a stale plugin that still ships its own MCP server (for example 0.1.1) plus the direct entry.
- `bushi doctor` health: `engram version`, `engram protocol-mode claude-code` is `slim`, plugin version, and `jq`/`curl` present (the plugin hooks need them).
- Manifest: records whether Bushi installed the plugin (per config directory); the global record holds the previous protocol mode and, when Bushi installed the binary, its install method (brew formula, or download path and hash). Uninstall reverts only those, removes the `engram` binary only with the opt-in `--remove-engram`, and never deletes memory data (`~/.engram`); see Uninstall.
- No mirror of the task document in Engram. At task close, one `mem_save` (what was built, decisions, document locator, commits) under a stable topic key, skipped silently when Engram is unavailable.
- The task document is the only source of task state; memory never overrides it. Resume: announcer, task document, then `mem_search` only for a named gap.
- The delegation Key Learnings block is dropped. `bushi-writer` performs no memory writes and returns learnings in its handoff; the parent saves them. Explorer and verifier have no Engram tools.
- The base Engram block is not copied into `CLAUDE.md`. The output style (parent only) carries, under `### Memory`: the `mem_current_project` guard and the `ambiguous_project` rules; the task document wins over memory; and the task-close save. It applies to every session, with or without a task. Changed 2026-11-28 (M8): the save-cadence line and "a memory failure never blocks the reply" are dropped, because Engram's own MCP server instructions carry both; moving the rules into hook or MCP text was rejected (hook text still counts in the start-up total, and the MCP instructions are Engram's). `bushi-writer` is told to make no memory writes. Opt-out flag: `--no-engram` (persisted like `--no-context7`); it removes the memory rules.
- Core vs adapter: core owns the memory capability (present or absent), the rule text, binary acquisition, the floor and ownership; the adapter owns `engram setup <slug>`, plugin detection, tool prefixes and the duplicate check.
- Risks: slim protocol mode is global per agent slug, so it also affects the user's non-Bushi sessions; setup needs the `claude` CLI and network (the marketplace is a git clone); the plugin starts `engram serve` (port 7437) and injects up to 16 KB of context per session; check plugin behavior, not its version tag.
- Verified in phase 2 (Engram 3.7.2, 2026-11-27): `engram setup claude-code` honors `CLAUDE_CONFIG_DIR`; with it set to `~/.claude-bushi`, `~/.claude` and `~/.claude.json` stayed unchanged. In the isolated directory it installs the plugin, writes the direct `mcpServers.engram` entry in its `.claude.json`, and rewrites `settings.json` (`enabledPlugins`, `extraKnownMarketplaces`, and with `--allow-memory-writes` 24 `permissions.allow` rules for both tool prefixes; the trailing newline is dropped). Uninstall has to account for those keys. Outside the config directory it creates `~/.engram/protocol-mode.json` even when the mode does not change.
- To review carefully in phase 2: whether the reduced rules (guard, failure rule, one cadence line, task-close save) keep the agent saving and closing as often as the base block does, in sessions with and without a task. If they fall short, fall back to the base Engram block (proactive save after decisions, session summary before done). The dedup (M8) is checked with the same evidence: save and close frequency with and without a task, old and new text interleaved on Haiku, 20 runs per scenario for the dropped lines, once Engram installs live (after T8 of `.bushi/tasks/engram.md`).

## Context7 (documentation MCP)

Status: decided.

- Measured usage before deciding: across the local transcripts (Aug-Nov 2026, 944 main sessions) context7 was called in under 1% of transcripts (exact counts differ between scans; Engram had about 3,800 calls). The base prompts never mention it; MCP tools are deferred behind tool search, and the server's own trigger ("when the user asks about a library") rarely matches coding tasks.
- Installed by default with no prompt, as a user-scope remote HTTP entry (`{"type":"http","url":"https://mcp.context7.com/mcp"}`, no key). No npx and no Node dependency (the base pinned npx 2.2.5; the remote server works anonymously). Privacy is the same as npx: both send queries to the Context7 API.
- Existing entries:
  - any existing user-scope `context7` entry, whatever its shape: foreign, not touched; `bushi doctor` reports it (no migration from another product's entry shape);
  - project or local scope entry: not touched (it takes precedence anyway);
  - Context7 plugin: not touched.
- Bushi's entry is hashed in the manifest; uninstall removes it only when unmodified, otherwise reports it.
- An API key is the user's choice and is documented; Bushi never stores one. Opt-out flag: `--no-context7`.
- Opting out means no Bushi Context7 at all: the next run removes Bushi's entry (and the `.claude.json` Bushi created for it, once empty) and the guidance lines. An entry the user modified is left in place and forgotten, so after opting back in it is foreign and never reclaimed. To opt back in, remove `"context7"` from `optOuts` in `<config dir>/bushi/config.json` and run `bushi install` again; there is no flag for it (decided 2026-11-28, M4).
- Live check 2026-11-28 (Claude Code 2.1.332): with `CLAUDE_CONFIG_DIR` set, `bushi install` wrote the entry to that directory's `.claude.json` (mode 600) and `claude mcp list` showed `context7: https://mcp.context7.com/mcp (HTTP) - ✔ Connected`.
- Guidance (amended 2026-11-28, M4: the start-up budget had no room for the full line in the output style): the output style carries the short line "Before coding against a library API not already used in this repo, look up its docs with context7; queries name public libraries only."; the `bushi-writer` body, which is not start-up text, carries the full line below. Explorer and verifier have no MCP tools. Both lines are omitted when Context7 is opted out. Full line: "Before writing code against a library API you have not already seen used in this repo, or when a library error or version change is the problem, look up its docs with context7 (resolve the id once, then one specific query); skip it when the repo already shows the usage. Queries name public libraries only: no proprietary code, internal identifiers, or secrets."
- `bushi doctor` reports ownership, foreign or duplicate entries, project shadowing and reachability (warn only). Failures are warnings.
- Core vs adapter: core owns the docs-lookup capability, the rule text, the endpoint and ownership; the adapter owns the entry shape, config path, scope detection and tool names.
- Risks: anonymous limits are per IP (shared behind a corporate NAT); the remote server version floats, so tool names could change; the server's instructions are third-party text; a corporate proxy may block the host.
- Phase 2: call rate with the guidance line, anonymous 429 rate, and a live test of `.claude.json` under `CLAUDE_CONFIG_DIR` (documented as relocated: claude-directory, checked 2026-11-27).

## Install pipeline

Status: decided.

- One convergent command, `bushi install`: it computes the desired state and converges; running it again is the sync. No separate `sync` command. Upgrade re-runs it with the new binary (exec), never deferred to a later launch.
- No component selection, presets, persona picker or scope flag. Desired state = binary + the Bushi config (thresholds, opt-outs). Opt-outs such as `--no-context7` are persisted in that config, otherwise the next convergent run would undo them. The manifest stays a pure ownership record.
- Fixed ordered step list in code, no planner graph: Bushi-owned files first (output style, agents, skills), then `settings.json` (Claude Code reloads it live in running sessions, so it must never point at files not yet on disk), then `.claude.json`, then external steps (Engram).
- Plan before apply. Every Bushi-owned artifact (whole files, JSON entries, env var) is classified against manifest and disk:
  - create; update (disk matches manifest); unchanged;
  - user-modified (disk differs from manifest): skipped and reported;
  - foreign (exists, not in manifest): skipped and reported, except the overwrites decided per feature (env var) and `outputStyle`, which follows the env var rule: overwritten, previous value recorded and reported;
  - retired (in manifest, no longer desired): removed when unmodified, else reported;
  - missing (in manifest, deleted on disk): recreated; this is also how a user resets a modified artifact.
  - A foreign entry identical to Bushi's (for example a permission rule the user already had) is never claimed.
  - One-time seeds (`deny` when absent) are recorded as seeded and not re-added if the user removes them.
  - A previous value is captured once; a re-run never replaces it with Bushi's own value.
  - Env var changed by the user after install: skipped and reported on re-run (the SessionStart hook already warns).
  - JSON entries are hashed by canonical value, not bytes (Claude Code rewrites `.claude.json`).
  - `--dry-run` prints this real plan.
- Manifest: the only state. One per config directory, inside it, keyed by the absolute symlink-resolved path; a different `CLAUDE_CONFIG_DIR` is an independent install. It has a schema version; an older binary refuses a newer manifest. An intent record (planned entries and hashes) is written before apply and finalized after, so a crash never leaves Bushi's own artifacts looking foreign: a pending entry whose disk hash equals the planned hash is owned. Engram ownership (binary, plugin, previous protocol mode) is global and lives in one user-level record, never reverted while another install still uses it; the previous mode is read before `engram setup`.
- Whole-run lock next to the manifest, non-blocking with a clear message. New and small (the base `filecoord`/`statecoord` primitive is cut). It guards Bushi against Bushi only.
- JSON: malformed `settings.json` or `.claude.json` fails the plan before any write (the base silently treated it as `{}`). Edits are surgical set/delete at a path, leaving other bytes intact. Both files use re-read, compare and retry, since Claude Code writes them too. Existing file mode is kept (`.claude.json` 0600), writes are atomic with fsync of the file and parent directory, and equal bytes are not rewritten. Symlinked files are written through to the resolved target, including a dangling symlink, which is never replaced by a regular file. A shared JSON file Bushi creates is 0600, since `.claude.json` holds credentials.
- `.claude.json` is resolved under `CLAUDE_CONFIG_DIR` when set (documented in `claude-directory.md`; the base hardcodes `~/.claude.json`).
- No rollback: atomic per-file writes plus the intent record make a failed run a valid partial state that the next run converges; hooks fail open. Whole-file restore of `settings.json` or `.claude.json` would erase what Claude Code wrote meanwhile (trust, `/config`, MCP entries).
- Verify after apply: owned files by hash; shared JSON per entry (present with the planned value). A mismatch in shared JSON means a concurrent writer: reported, non-zero exit, nothing reverted.
- Existing configuration, product-agnostic (no detection of any specific harness, the base included): when the config directory already has instructions in `CLAUDE.md` (size reported in approximate tokens) or hooks Bushi does not own, install warns prominently, never migrates or removes them, and recommends an isolated config directory (ADR 0003).
- `doctor` and `uninstall` reuse the same plan and classification (decided in their parts).
- Port from base: atomic writer, symlink and parent-directory checks, the `.claude.json` merge with its retry, 0600 handling and `isManaged` predicate. Drop: planner, pipeline runner (a fixed list is a loop), `state.json`, the unused manifest design, multi-OS package-manager resolution beyond what the Engram install needs.
- Phase 2: live-test `.claude.json` under `CLAUDE_CONFIG_DIR`; check that Claude Code tolerates Bushi's directory inside the config dir; check the manifest design against the base uninstall before freezing it. The isolated config directory needs its own login: on macOS the Keychain entry is keyed per config directory (authentication, checked 2026-11-27). Verified live (Claude Code 2.1.332, 2026-11-27): the Keychain service is `Claude Code-credentials-<first 8 hex of sha256(CLAUDE_CONFIG_DIR)>` (no suffix for the default directory), hashed from the raw variable: `~/.claude-bushi` was logged in while `~/.claude-bushi/` and `~/.claude-bushi/../.claude-bushi` reported `loggedIn: false` for the same directory.
- Minimum supported Claude Code version: 2.1.328, one constant in the Claude Code adapter, bumped only together with this bullet and its evidence. Changelog floors: 2.1.251 (`CLAUDE_CODE_SUBAGENT_MODEL` becomes a default), 2.1.257 (`permissions.ask` honored in auto mode inside subshells; `_FORCE` variable), 2.1.267 (subagent effort frontmatter). 2.1.328 is the earliest changelog mention of `PostToolBatch` and sets its current refused-call semantics; its introduction is not recorded. Not established by the changelog: `outputStyle`, `.claude.json` under `CLAUDE_CONFIG_DIR`, settings `env` reaching hooks, agent `tools` frontmatter, `CLAUDE_CODE_EFFORT_LEVEL` priority, `allowManagedHooksOnly`. Tested only on 2.1.332. The minimum is advisory: `bushi install` (and each directory `bushi upgrade` converges) reads `claude --version` once with a short timeout, warns when it is below the minimum, missing or unparseable, and always proceeds with an unchanged exit code. Hooks never check it.

## Backup and rollback

Status: decided (drop).

- No backup directory, retention or `restore` command, and no automatic rollback (see Install pipeline).
- Why: Bushi-owned files are regenerated from the binary; shared JSON is edited surgically; overwritten values are kept in the manifest and restored by uninstall; malformed files fail before any write. Claude Code keeps its own copies of `.claude.json` in `backups/` (five newest, made when Claude Code rewrites it), a partial net only.
- Replacement: a pre-write check for shared JSON. Before the atomic rename, Bushi parses the original and the result and aborts without writing unless the difference is exactly the planned operations. It prevents damage from a Bushi bug instead of recovering from it.

## Uninstall

Status: decided.

- `bushi uninstall` is full only, per config directory. No per-component uninstall: opting out of a component is a config change plus a re-run of install (the classifier removes retired artifacts). Flags: `--dry-run` (real plan; takes the lock and writes nothing, including the global Engram record) and `--yes`. The interactive confirmation shows the plan; without a TTY, `--yes` is required.
- Driven only by the manifest and the install classifier. "Unmodified" and "still Bushi's" compare against the hash or value recorded in the manifest, never against the running binary's content or path (a newer or moved binary must not see everything as modified). Intent-record entries whose disk hash equals the planned hash count as owned.
  - Owned and unmodified: removed. Modified: kept and reported. Missing: nothing.
  - Overwritten values (`outputStyle`): the previous value is restored only if the current value is still Bushi's, else left and reported; a previous "absent" deletes the key. A restored `outputStyle` naming a style that no longer exists is restored anyway and reported.
  - Seeded `deny` rules: removed per entry while still present; rules the user added are kept; `deny` is pruned only if empty and created by Bushi.
  - Never deletes a whole object (`permissions`, `hooks`, `mcpServers`): only Bushi entries, pruning containers Bushi created and left empty.
  - A shared JSON file Bushi created (such as `settings.json`) is deleted once only `{}` remains; anything another program or the user added keeps it.
- Same JSON safety as install: surgical delete, pre-write diff check, fail closed on malformed JSON, symlink write-through, re-read retry, whole-run lock.
- Order: references before referents. Shared JSON first (`.claude.json`, then `settings.json`, so a running session stops referencing hooks and the output style first), then owned files (skills, agents, output style), then Engram, then the manifest and Bushi's directory, tolerating a hook recreating its state file meanwhile. The report says to restart running Claude sessions (settings and the output style; agent files are reloaded live, except under `--add-dir` or `--disable-slash-commands`). No session detection.
- Engram (changes the Engram decision):
  - The `engram` binary is not uninstalled by default: other harnesses, other agents or the user's CLI may use it, and Bushi cannot detect them. The report prints the removal command for its install method.
  - Opt-in `--remove-engram`: one-shot, never implied by `--yes`, never persisted; shown as a plan line (also in `--dry-run`). The TUI offers it as a checkbox mapped to the same one-shot flag.
    - Allowed only when the global record says Bushi installed the binary and this is the last Bushi install, evaluated after pruning stale installs. Otherwise skipped with the reason and the manual command; the exit code is unaffected.
    - Last Engram sub-step: after plugin uninstall and protocol-mode restore (both need the binary). Skipped if either failed or an Engram plugin remains in this config directory.
    - By recorded method: `brew uninstall` when `engram` on PATH still resolves to the brew formula (tap left in place, never `--zap`); for a download, delete only the symlink-resolved file, refusing on hash mismatch. Detached stdin and a timeout.
    - The plan shows, before confirmation: a direct `mcpServers.engram` entry, and the fixed line "other tools using engram will break; Bushi cannot detect them all".
    - `~/.engram` is never deleted; the report prints its path and notes that a running `engram serve` is left alive. A failure is a warning with the manual command.
    - Applies under the same rules on the missing-manifest path, which is driven by the global record.
  - Plugin ownership is per config directory (plugins live under it) and is recorded in that directory's manifest; it is uninstalled with `--keep-data` (plain uninstall deletes the plugin data). Needs the `claude` CLI; a failure is a warning. Pending the phase-2 check that `engram setup` honors `CLAUDE_CONFIG_DIR`.
  - The protocol mode is restored only when the last Bushi install leaves and it is still `slim`. Engram has no command that sets the mode without re-running setup, so Bushi edits only the slug's key in Engram's `protocol-mode.json` (`$ENGRAM_DATA_DIR`, else `~/.engram`), atomically and only while it is still `slim`; a file that is not a flat object of strings is left unchanged with a warning naming `engram setup <slug> --protocol=<mode>` (decided 2026-11-28, M8). The global record drops the previous mode when the last install leaves.
  - The global record drops installs whose manifest no longer exists, at install and uninstall.
  - Engram failures are warnings and do not keep the manifest; the global record keeps the remainder.
- Missing or corrupt manifest: if the global Engram record still lists this directory, the Engram step is finished. If Bushi artifacts are detected (doctor's detection: hook commands running a `bushi*` binary with `hook`, whatever its path, `bushi-*` files, `outputStyle`, the env var), they are listed with manual removal steps, nothing is deleted (no ownership proof), and the exit is non-zero. An older binary than the manifest refuses with an "upgrade bushi" message.
- Partial failure: each step is atomic; a failed non-Engram step keeps its manifest entries so a re-run finishes the job. Non-zero exit with the list.
- After success: the manifest, the Bushi config (opt-outs, thresholds) and hook runtime state under the config directory are deleted. The report says that opt-outs such as `--no-context7` are lost, and lists kept modified artifacts as now the user's, to delete before reinstalling (otherwise install skips them as foreign).
- Not removed: the `bushi` binary (the report lists remaining installs from the global record and suggests removing the binary only when none remain; if the binary was already deleted, reinstall it and run uninstall, or follow the manual list); project state (`.bushi/tasks`, `$(git rev-parse --git-dir)/bushi/`, `.git/info/exclude` lines), mentioned as a note.
- Dropped from the base: `legacyassets` (Bushi has no legacy), backup snapshots, per-component and per-agent flags. Configuration Bushi does not own is never touched.

## Upgrade

Status: decided.

- One command, `bushi upgrade`, with `--check` and `--dry-run`; no separate `update`. No version check in other commands or hooks: no self-update, no prompt, no background check, no cooldown state. Only exception: the TUI checks when it opens (see TUI).
- Flow: take the global lock; replace the bushi binary; exec the new binary through the stable invocation path (never the old resolved path); the new binary upgrades Engram, then converges every install in the global record (which lists all installs, including those where Engram failed or was opted out), one per `CLAUDE_CONFIG_DIR`. Per-directory locks are non-blocking: a held one marks that directory failed and the rest continue. Any directory failure gives a non-zero exit. When already on the latest version, it still converges if the desired-state digest differs, which repairs an upgrade done outside Bushi.
- Binary replacement, method detected at run time from the resolved path:
  - brew: `brew upgrade` (detached stdin, generous timeout, process group killed on timeout), then verify the version actually changed; `--check` says when brew lags the release.
  - release download: `releases/latest` redirect and `releases/latest/download/checksums.txt` (no GitHub API, no token lookup); minisign-signed checksums plus sha256 (port of the base download path); refuse a tag not newer than the running version (tag from the signed trusted comment); stage beside the target, rename to a new inode (an arm64 binary modified in place is killed on macOS), read back, fsync; clean a stale `.new` at start.
  - unwritable target or unknown manager (nix, mise, go install): print the command, never sudo.
  - Signing keys: current and next embedded; a binary holding only retired keys fails closed and prints the install.sh or brew command.
  - Stable channel only; Windows not supported initially.
- `install.sh`: fetched from a tag, not `main`; verifies minisign when available, else sha256 with a notice; accepts a version, which is also the rollback route (uninstall with the new binary, then install the old version, since an older binary refuses a newer manifest).
- Engram (user decision: always upgraded, whoever installed it; `bushi install` still only reuses it):
  - Runs in the new binary after the exec, under the global lock, before convergence.
  - brew-owned: `brew upgrade engram`; "latest" is brew's target (`brew outdated`), pins respected, verified as at or above that target. No `brew tap`/`brew trust` calls.
  - Release binary: only a regular, user-owned file whose `engram version` is a clean `X.Y.Z` below the latest `^vX.Y.Z$` tag with a platform asset. Checksum verified (integrity only, same origin). Staged beside it; the old file is kept until the new `engram version` equals the target, restored on failure.
  - Anything else (dev build, shim, go install, root-owned): print the command. Several `engram` on PATH: upgrade the first, warn about shadowed ones, print the resolved path.
  - Upgrading never creates ownership: the global record's method, path and hash change only for a binary Bushi installed, the hash written after the rename (a crash in between makes `--remove-engram` refuse, the safe failure).
  - Each manifest records the Engram version used by its last `engram setup`; convergence re-runs setup when it differs from the installed binary, otherwise skips it when the plugin is present and the mode is `slim`.
  - Failures are warnings. The report prints the previous version and prominently says to restart Claude sessions (a running `engram serve` keeps the old binary).
- Transition contract: an unknown or retired `bushi hook <event>` exits 0 with empty output; hooks read the N-1 manifest schema read-only; only `install` migrates the manifest, under the lock; doctor and uninstall read old schemas without migrating.
- Skew: the SessionStart hook compares the build-time desired-state digest with the manifest's (no disk hashing, no version strings) and warns "run bushi install"; a manifest newer than the binary warns "upgrade bushi". Only on `source=startup`, main thread only. Hooks never converge config and take no lock.
- `--check` and `--dry-run` write nothing (including the global record); offline or rate-limited is reported as unknown with a distinct non-zero exit and "nothing changed"; "manual" is reported apart from "failed".
- No backup on upgrade.

## Doctor

Status: decided.

- `bushi doctor` = the install plan in read-only mode (missing, modified, foreign, retired, pending intent, skew) plus a registry of checks, each landing with its feature: Engram, context7, hooks, permissions, effective `outputStyle`, project agent shadowing, existing configuration (`CLAUDE.md` instructions, foreign hooks), `claude` on PATH, bushi duplicates on PATH. Added checks: recent entries in the Bushi hook log, manifest schema newer than the binary, a hook command path that differs from the running binary while both exist, stale installs in the global record, a leftover `.new` or stale lock, upgrade method and writability.
- Scope: the current config directory by default, `--all` for every recorded install. Truly read-only: no intent record, no global-record pruning, non-blocking on the lock. `dontAsk` is read from settings only, not from live sessions.
- Output: one line per check (ok, warn, fail) with a remedy; `--json` with a schema version and stable check ids. Fail means Bushi cannot work as installed (missing owned artifact, hooks disabled, dead hook path, unreadable or newer manifest); everything else is a warning. Exit 0 without fails, 1 with any fail, 2 on internal error.
- Config directory spelling (macOS, warn-only, once per run, not per `--all` install): warn when `CLAUDE_CONFIG_DIR` is set and differs from its lexically clean absolute form (relative, trailing slash, `.`/`..`, doubled slashes), or is set explicitly to the default `~/.claude`. Claude Code keys the login Keychain entry by the raw variable, and an explicit default gets its own entry, so another spelling of the same directory looks logged out (verified 2026-11-27: unset logged in, `CLAUDE_CONFIG_DIR=~/.claude` logged out). Symlinks are not resolved for this check: a symlinked path used consistently is a stable key. Remedy: prints the clean value (or unsetting the variable for the default), says to use one spelling everywhere, and that changing it requires logging in again. Doctor sees only the environment of the shell it runs in. Install, uninstall and the manifest keep keying on the absolute symlink-resolved path whatever the spelling.
- Claude Code version (extends the `claude` on PATH check, warn-only, once per run): the first `X.Y.Z` in `claude --version` of the first `claude` on PATH is compared with the minimum (see Install pipeline). Below it: warn with both versions and the remedy "update Claude Code". Not on PATH, timeout or no parseable version: warn "version unknown", never treated as below. Never a fail: an older version is not proven unable to run Bushi, and the binary on doctor's PATH may not be the one running sessions.
- No fix mode: owned artifacts are fixed by `bushi install`; the rest prints manual steps.
- Built in M5 (2026-11-28): the read-only plan (not installed, unrecorded artifacts, manifest, config, interrupted install, skew, artifact states), hook path and disabled hooks, effective `outputStyle` and `dontAsk` from the settings files doctor can read (managed file and `managed-settings.d/`, project local at the git root, shared project, user; `--settings`, MDM and server-managed settings are invisible), project agent shadowing, shadowed allows, config directory spelling, duplicate binaries on PATH, Context7 and the existing-configuration checks. Built in M8: `--all` (one section per recorded install; `--all --json` prints `{"schema": 1, "failed": bool, "installs": [{"configDir", "failed", "findings"}]}`), `stale-installs` (read-only, never prunes) and the Engram checks (`engram-version`, `engram-protocol-mode`, `engram-plugin`, `engram-tools`, `engram-duplicate`, warnings at most). Not yet: the hook log (M7), upgrade method and leftover `.new` (M10), model override (M9). The stale-lock check is dropped: the lock is a `flock` on a file that always exists. Check ids are stable; `--json` prints `{"schema": 1, "failed": bool, "findings": [{"id", "level", "message", "remedy"}]}`.
- Network: context7 reachability is warn-only with a short timeout, any HTTP response counts as reachable; `--offline` skips it. Engram health uses `engram version` and protocol mode, not an MCP handshake.

## Adapters

Status: decided (ADR 0006).

- The adapter describes, core writes. Core owns the runtime-neutral desired state (working instructions and persona text, agent specs, skills, guard list, hook checks, memory and docs capabilities, config) and all machinery (plan, classify, apply, verify, manifest, intent record, surgical JSON writer, locks, upgrade, uninstall, doctor). Every applied artifact is stored in full in the manifest (location, operation, policy outcome, previous value); uninstall never calls the adapter's render.
- Artifact: two kinds, whole file and JSON entry in a named file (the env var is `env.X` in `settings.json`). Each has a stable ID independent of content; array members (permission rules, hook entries) are addressed by identity (rule value, hook command); an `OnForeign` policy (skip, overwrite-recording-previous, overwrite-if-predicate evaluated at plan time with only its outcome stored); seed-once with a precondition, tracked per element; a container-created flag for pruning. Never claiming an identical foreign entry is the core default.
- `Render` is pure and ordered: inputs are desired state, config root, the stable bushi invocation path and config; no disk reads. Its order is the install order; uninstall applies the reverse. The skew digest is computed from core desired state plus an adapter render version, not from rendered output (hook commands carry a machine path).
- Adapter surface (Claude only): identity and runtime id; `ConfigRoot` (resolves `CLAUDE_CONFIG_DIR`, `.claude.json` under it); `claude` on PATH (no version); `Render`; typed Engram pieces (slug `claude-code`, plugin-installed probe, plugin uninstall argv, duplicate-registration check) while core owns the Engram sequence and both records; one `RuntimeChecks` returning neutral findings tagged by consumer (doctor, SessionStart, install); the skill reference form value; the model catalog (aliases and the efforts each supports).
- Hook codec is a separate small interface (`bushi hook` must not load plan code): decode event stdin, encode the neutral result, parse transcript usage. The neutral result has an audience per message (user-facing `systemMessage`, model-facing `additionalContext`).
- Instruction text: core hands named sections (persona, working instructions, role contracts) through the thresholds template with strict missing-key failure; the adapter picks the channel (Claude: output style and agent bodies). No placeholder vocabulary until a sentence names a runtime tool. A test checks each rule reaches the parent channel exactly once.
- The runtime id (`claude-code`) is stored in the manifest and the global record now; the Engram protocol mode is keyed by slug.
- Not ported: the other 18 adapters, registry and factory, capability manifest, `Supports*` booleans, the RDD contract claim, `InstallCommand` (Bushi never installs Claude Code). Capability gaps are modeled when a second adapter needs them.
- Product-agnostic: no adapter or core code detects or special-cases any other harness (the base included); existing configuration is handled by the generic classifier and the existing-configuration check.
- Tests: classifier tables of literal artifacts against fixture JSON and manifests (no fake adapter); Claude golden renders; hook codec round-trips; end-to-end runs in an isolated `CLAUDE_CONFIG_DIR`; render determinism; install then uninstall restores fixture `settings.json` and `.claude.json` byte for byte. The adapter contract suite is written with the second adapter.

## Model and effort override

Status: decided.

- No separate feature: the per-agent override in the Bushi config (see Subagents) is the only source. Frontmatter is the only channel: the parent instructions never tell the model to pass a `model` parameter (it outranks frontmatter), and the base's model table in the routing prompt is not ported. No presets.
- Set from the CLI with `bushi config set` or from the TUI models screen; validation lives in core and both paths share it. Applying writes the config and runs the install code path (the frontmatter changes only when install renders it), showing the plan first. A user-modified agent file is skipped by the classifier and the result says the override was not applied. Changes apply from the next delegation (agent files reload live).
- Catalog owned by the adapter: the aliases `sonnet`, `opus`, `haiku`, `fable` plus a free-text full model ID. Effort is required only when the model supports it; an unknown ID accepts any effort with a warning, not a block. "Reset to inherit" removes the override.
- The models screen and doctor warn when the override has no effect: `CLAUDE_CODE_SUBAGENT_MODEL_FORCE` ignores frontmatter `model`, `CLAUDE_CODE_EFFORT_LEVEL` beats frontmatter `effort` (read from settings `env` only).
- Docs check 2026-11-27 (model-config): Fable models and Opus 5.5, Sonnet 5.5, Haiku 5.5, Opus 5, Sonnet 5, Opus 4.8, Opus 4.7 support `low` to `max`; Opus 4.6 and Sonnet 4.6 lack `xhigh`; an unsupported level falls back to the highest supported one at or below it, so the catalog warns and never blocks. Phase 2 checks: whether a running or resumed subagent keeps its old model, live agent reload under a non-default `CLAUDE_CONFIG_DIR`.

## TUI

Status: decided.

- A thin layer over the CLI, in core: no logic of its own; every screen calls the same operation the CLI command calls. Started by `bushi` with no arguments; with no TTY it prints help and exits. Every operation stays available through commands and flags.
- Screens: main menu (install, upgrade, uninstall, doctor; resolved config directory and installed version); models (see Model and effort override); uninstall (the same plan confirmation as the CLI, plus the one-shot `--remove-engram` checkbox, never persisted); progress and result per operation. Doctor stays read-only: no fix button.
- Update check on open: asynchronous (the menu renders at once), same code path as `bushi upgrade --check`, no stored state or cooldown; offline shows "could not verify". Upgrading is always an explicit menu action. Cost: one request to GitHub per open.
- Each action takes its lock itself; the TUI never holds a lock across screens.
- Tests: screens depend on one operations interface also used by the CLI commands; update and view tested as pure functions against a fake, plus one test per menu action asserting it calls the same operation as its command.
- Phase 2: library choice (four screens may not need a full TUI framework).

## Dropped accessory features

| Feature | Decision | Reason |
|---|---|---|
| Agent Builder | Drop | Generating subagents with AI is a separate feature, not Bushi administration. |
| GGA (AI commit/PR reviewer binary) | Drop | User decision: a third-party tool outside the Claude Code harness. |
| Community tools / CodeGraph | Drop | User decision. |
| Theme | Drop | User decision: base-branded visual theme. |
| Strict TDD marker | Drop | Retired by the base itself; test-first is the default working rule. |
| Gentle Shell / Pi | Drop | Separate runtime; Bushi targets Claude Code. |
| OpenCode / Kilo specifics | Drop | Other runtimes' agents and plugins. |
| Bench | Drop | Repository-internal tooling, never installed. |
