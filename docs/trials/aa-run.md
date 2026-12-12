# A/A trial and decision rule

Fixed before any pilot or counted run of the `locate` and `deliver` scenarios (bushi-scenarios). The commit that adds this file is the baseline every run is built from; each run's key names it as `bushi_commit`, which proves the rule predates the data. Changing anything below after the first counted run voids the runs it would judge.

## Setup

- Model `claude-sonnet-5-5` for every run, Bushi's agents overridden to it at effort medium; one `TRIAL_CONFIG_DIR`.
- Driver `trial/lib/run.sh` with `TRIAL_SCENARIOS` naming bushi-scenarios, run from a checkout pinned at the baseline commit.
- Cost is priced with bushi-scenarios `prices.json` (USD per million tokens: input 2, cache write 4, cache read 0.10, output 10); its sha is logged with the results.

## Pilot

Two runs per scenario, arm `pilot`, roots `~/bushi-trials/pilot-locate` and `~/bushi-trials/pilot-deliver`. The fixture is frozen only when every pilot run shows:

- `run.json`: `memory_excludes` equal to what `run.sh --check` prints, `ancestor_memory` empty, `memory_scan_unparsed` 0, and `fixture_hash` equal to `run.sh --check`;
- `bushi trial grade` grades it, and `bushi trial analyze` shows spend from one model only;
- no unscripted question, and no turn longer than half of `TURN_TIMEOUT` (600 s);
- for `locate`, at least 6 lookups before the first edit.

A pilot that fails changes the fixture or the driver, and both pilot runs of that scenario are repeated. Pilot transcripts may be read; after the freeze, no transcript is read until the A/A table is logged.

## A/A protocol

- Arms `x` and `y`, built from the same commit, in roots `~/bushi-trials/aa-<scenario>-<arm>`.
- 10 valid runs per arm per scenario. Runs go in batches of 3 concurrent runs of one arm (slots 0-2), arms alternating, batch sizes 3, 3, 3, 3, 4, 4 per scenario; a recorded coin flip picks the first arm. Batches of two arms never overlap in time.
- Invalid runs, decided by these rules alone:
  - no `transcript.jsonl` (turn timeout, claude exit, unknown dialog, transcript count): rerun in the same arm;
  - not isolated (`memory_excludes` absent, `ancestor_memory` not empty or `memory_scan_unparsed` above 0): excluded and replaced, and the batch stops until the cause is found;
  - ungradable because the hidden runner timed out: valid, counted as an escape and incomplete; ungradable for any other cause: infrastructure, rerun;
  - incomplete, dirty or with an unscripted question: valid;
  - more than 3 replacements in one arm: stop, no verdict.
- Invalid run directories move to `<root>/invalid/` with their reason logged before grading.
- `bushi trial grade` and `bushi trial compare --runs <x> <y> --prices prices.json` run once per scenario, after both arms hold 10 valid runs.

## A/A pass criteria

- Validity: all 40 runs isolated, one fixture hash per scenario, one Bushi commit and Claude Code version across all roots.
- Primary: the `cost (USD)` ratio y/x has a 95% interval containing 1 on both scenarios. A scenario that misses gets 10 more runs per arm, once; still missing at 20 per arm, an arm-dependent bias is looked for before any A/B run.
- Other rows: at most 3 of them with p < 0.05.
- Outcome: runs with an escaped regression, complete runs and runs passing every feature test each differ by at most 2 of 10 between arms.
- Effect size: per scenario, CV = IQR / (1.349 x median) of cost; detectable effect = 2.8 x CV x sqrt(2/n). When it exceeds 20% at n=10, later A/B runs of that scenario use n=15 or 20; above 20% even at n=20, that scenario gives no cost verdict.
- Sensitivity: a scenario with 18 or more of 20 runs escaping, or 2 or fewer complete, cannot carry the quality veto: its fixture changes, is piloted and frozen again, and its A/A is repeated. A scenario with 0 of 20 escapes keeps the veto, and every verdict on it says the veto's sensitivity is unproven.

## Decision rule for the five points

Each point is one A/B run with a concurrent control: arm `a` the current text, arm `b` the change, the same protocol, invalid-run rules and n as the A/A of its scenario. Point 1 (mapping trigger) runs on `locate`; points 2-5 (stacked verification, prescriptive rules, comment rule, rituals) on `deliver`.

- Primary metric: the `cost (USD)` ratio b/a and its 95% interval.
- Quality veto: `b` fails when it is worse than `a` by 3 or more of 10 runs on any of: runs with an escaped regression, complete runs, runs passing every feature test. Worse by exactly 2 extends both arms to 20 runs, once, with the veto at 4 or more of 20. Point 5 also fails the veto when the memory-modes scenario shows a capture loss under the rule in `memory-modes.md`. The veto sees only losses of about 30 points.
- Verdict:
  - adopt: the veto passes and the interval lies entirely below 1;
  - reject: the veto fails, or the interval lies entirely above 1;
  - tie (the interval contains 1, the veto passes): the current text stays for points 1 and 2, which change behaviour; the simpler text wins for points 3 to 5, which delete text.
- Comment density and every other row are reported, never deciding.
- Five primary tests are declared here and each is read alone; the A/A's false-positive count is quoted beside each verdict.
- Fixed n, no interim look at results, at most the one extension above.

## Amendment 1, before any counted run

Written after the pilots and before the freeze; pilot transcripts were read, as the Pilot section allows. The commit that adds this amendment replaces the commit that added this file as the baseline of every counted run.

- Pilot finding: four `locate` pilot runs (fixture hashes b54868bd and 62a355e6, which differ only in `.gitignore`) made 6, 6, 4 and 4 lookup calls before the first change to a tracked file, each call reading several files (9 to 12 files, about 3K tokens of tool output), and none launched `bushi-explorer`. Counted by calls, the gate "at least 6 lookups before the first edit" fails on the current hash.
- The `locate` lookup gate is withdrawn. `locate` is frozen at 62a355e6 as a short fault-fixing scenario and its A/A measures noise only. Every other pilot gate line stands.
- Point 1 is not judged on `locate` as frozen. Before its A/B, a changed or new scenario must pass this gate in two pilot runs per arm: every arm `a` run makes at least 8 read-only tool calls, or takes in at least 10K tokens of tool output, before the first change to a tracked file by any tool; and `bushi-explorer` is launched in at least one of the four runs. That scenario is then frozen and given its own A/A under this document. A scenario that misses the gate after one redesign leaves point 1 reported as untested, not as a tie.
- `deliver`: its visible tests assert both trap behaviours and turn 3 asks to run them, so an escape needs a commit on a failing suite; 0 of 4 pilot runs escaped. The Sensitivity criterion is unchanged and decides after the A/A.

## Amendment 2, before the deliver redo

Written after the deliver A/A stopped without a verdict and before any deliver run of the redo.

- Finding: 6 deliver runs timed out at turn 4. The host's shell aliases `ls` to eza, which waits on stdin after a heredoc; the Bash call went to the background at 120 s and the session status stayed working until the 600 s turn timeout. No deliver run was graded or compared.
- The deliver A/A at 28fb2ab is void. The locate A/A at 28fb2ab stands; the same alias was present in its runs, and none of them had a Bash call time out.
- Driver: the session's Bash runs `/bin/bash` (`CLAUDE_CODE_SHELL`), since Claude Code ignores `ZDOTDIR` and always sources `~/.zshrc` for zsh, so the user's aliases stay out; a turn ends once the session transcript records its end. Earlier runs, the locate A/A included, ran in the user's zsh. The commit adding this amendment and that driver change is the baseline of the deliver redo.
- Fixture: deliver turn 4 ends with "There is no ticket."; deliver gets a new hash, a 2-run pilot and a freeze. Replacement counts restart.
- Pilot gate, added: no Bash call moved to the background, and a bare `ls` in the session lists files.
- Invalid-run rules, added: a turn that ended with a background task still running is valid. "Unscripted question" means a dialog question recorded in the key.
- Setup unchanged: one `TRIAL_CONFIG_DIR` for both arms, arms alternating as in the A/A protocol, a new coin flip.

## A/A result, 2026-12-11

Model `claude-sonnet-5-5`, one `TRIAL_CONFIG_DIR`, arms alternating in batches of 3, 3, 3, 3, 4, 4; cost priced with bushi-scenarios `prices.json` (sha256 6340152ebf47).

| | locate (28fb2ab, fixture 62a355e6) | deliver (a52af31, fixture 39c91e92) |
|---|---|---|
| Valid runs x / y | 10 / 10, no replacement | 10 / 10, no replacement |
| Cost per run, median x / y | $0.31 / $0.32 | $0.68 / $0.70 |
| Cost ratio y/x, 95% interval | 1.01 [0.89, 1.06] | 1.02 [0.91, 1.10] |
| Other rows with p < 0.05 | 0 | 0 |
| Feature tests passed | 40/40 each | 30/30 each |
| Runs with an escaped regression | 0/10 each | 0/10 each |
| Complete | 10/10 each | 10/10 each |
| Cost CV, x / y | 9.6% / 4.6% | 4.4% / 10.6% |
| Detectable effect at n=10 (larger CV) | about 12% | about 13% |

Verdict: both scenarios pass; A/B runs keep n=10 per arm. Neither scenario had an escape in 20 runs, so every verdict on them says the quality veto's sensitivity is unproven; locate does not judge point 1 (Amendment 1). The deliver A/A at 28fb2ab was void (Amendment 2); its redo took 17 minutes for 20 runs, the void attempt about 70. The locate runs ran in the user's zsh, the deliver redo in `/bin/bash`.

## Amendment 3, before any A/B run

Written after the A/A result and before any A/B run. The commit that adds this amendment is the baseline of the deliver redo below and of every later run.

- Finding: the deliver redo took 17 minutes for 20 runs because arms never overlapped; each batch lasted as long as its slowest run (about 157 s in deliver). In the 40 counted runs every first API call read 23.1K to 23.7K cached tokens whatever its place in a batch, and no transcript holds a rate-limit or overloaded error, so running more sessions at once moves neither cost nor quota.
- Setup: one config dir per arm. Each run reinstalls Bushi into its config dir, so `run.sh` binds a config dir to one trial root and refuses another unless `TRIAL_CONFIG_REBIND=1`; each key records `config_dir`. The second dir is a copy of the first without `projects/`, `sessions/` and history, its plugin paths rewritten, the copied Bushi hooks removed from its `settings.json`, logged in once. The copied Bushi manifest names the first dir's files, so install does not replace the copied hooks: a first pilot ran every hook twice in the second dir and was discarded. A recorded coin flip assigns the dirs to the arms.
- Protocol, replacing the batches of the A/A protocol: both arms run at once, in rounds of 3+3, 3+3 and 4+4 started together, arm `x` (or `a`) on slots 0-3 and arm `y` (or `b`) on slots 4-7. `TURN_TIMEOUT` stays 600 s. No round starts before the previous one has ended. A turn timeout pauses the experiment: no round starts until that run's `driver.log` and terminal screen are read; the run is then replaced under the invalid-run rules. `bushi trial grade` and no test suite run while sessions run; grading runs once, after the last round.
- Validity, added: one `config_dir` and one `config_hash` per arm, and the two dirs' `settings.json`, `bushi/config.json` and output styles equal once trial root and config dir paths are masked, checked after the pilot and after the last round.
- An extension to 20 runs per arm swaps the config dirs between the arms, so a difference between the dirs is told apart from an arm effect.
- `deliver` fixture: bushi-scenarios 498cead adds `depot import --check`, which lists every problem line of an export, an empty qty included, and shares its row parser with import. Skipping empty qty inside that parser silences `--check`; a hidden regression test catches it, and no visible test does. Fixture hash 7a561862 replaces 39c91e92: deliver gets a 2-run pilot, one run per config dir at the same time, a freeze, and its A/A again under this amendment before any A/B run on points 2 to 5. Replacement counts restart. The locate fixture shares the changed repo; locate judges no point (Amendment 1), so its A/A is not repeated.
- The deliver redo also reports, without deciding: minutes from the first run's start to the last run's end, and the median run wall time against the 157 s of the A/A.
- Point 1 gate of Amendment 1, how it is counted: over the whole run, subagents included; read-only calls are `Read`, `Grep`, `Glob` and Bash calls that write nothing, while `Skill`, `ToolSearch` and MCP calls do not count; tool output tokens are tool-result characters divided by 4; the first change is the first `Edit`, `Write` or Bash call that writes a tracked file.

## Deliver A/A under Amendment 3, 2026-12-11

Baseline 9a37617, bushi-scenarios 498cead, fixture 7a561862, model `claude-sonnet-5-5`, Claude Code 2.1.341. Coin flip: arm `x` on `~/.claude-bushi-trial`, arm `y` on `~/.claude-bushi-trial-2`. Rounds of 3+3, 3+3 and 4+4, both arms at once; cost priced with bushi-scenarios `prices.json` (sha256 6340152ebf47). A first pilot was discarded because the second dir ran every Bushi hook twice (see Amendment 3); the repeated pilot passed.

| | deliver |
|---|---|
| Valid runs x / y | 10 / 10, no replacement, no turn timeout |
| Validity | 20 runs isolated, one fixture hash, one `config_dir` and one `config_hash` per arm, the two dirs equal once paths are masked |
| Cost per run, median x / y | $0.74 / $0.71 |
| Cost ratio y/x, 95% interval | 0.95 [0.80, 1.16] |
| Other rows with p < 0.05 | 0 |
| Feature tests passed | 30/30 each |
| Runs with an escaped regression | 0/10 each |
| Complete | 10/10 each |
| Cost CV, x / y | 10.0% / 18.8% |
| Detectable effect at n=10 (larger CV) | about 24%; about 19% at n=15, 17% at n=20 |
| Minutes from first start to last end | 10.3 (17 in the A/A without overlap) |
| Run wall time, median | 162 s (157 s in the A/A without overlap) |
| Longest turn | 97 s |

Verdict: deliver passes under Amendment 3; running both arms at once is kept. The detectable effect exceeds 20% at n=10, so deliver A/B runs use n=15 or 20 under the Effect size criterion. No run escaped the new `--check` trap either: 0 of 20, so every verdict on deliver still says the quality veto's sensitivity is unproven.

## Amendment 4, before any explorer pilot

Written before any run of the explorer scenario below, after the review of a forced-explorer A/B (analysis `.bushi/analysis/point-1-delegation/explorer-ab-review.md`, decision D1). The commit that adds this amendment and the new routing lines is the baseline both arms share.

- Point 1 as an A/B on the mapping trigger is withdrawn. No Sonnet or Haiku trial session has launched `bushi-explorer` (0 of 177 trial transcripts), so no arm could show the trigger firing. Its replacement wording ships untested on outside evidence: inline lookups use parallel batches of bounded searches and line ranges; mapping is a judgment, not a trigger, and an explorer is launched only to sweep many files or directories for a conclusion. A before/after launch rate on real Opus sessions follows it, against the baseline of 28 launching sessions of 233. The Amendment 1 point 1 gate goes with it.
- New point "explorer efficiency": it measures the explorer given a launch, never the launch rate. Arm `a` is the baseline commit; arm `b` is the branch that changes the explorer prompt, its handoff, its turn cap (`maxTurns`) and the parent lines that pass a breadth word (`quick`, `medium`, `thorough`), read the returned ranges and never repeat the explorer's search. The verdict is on that bundle; the mechanism rows only hint at which part worked.
- Arms differ by commit: one commit and one config dir per arm, as in Amendment 3. `run.sh` runs `bushi config set` for the explorer after install, so the pilot checks that `maxTurns` is still in arm `b`'s agent file.
- Scenario: a new fixture in bushi-scenarios; `depot` is not changed, since locate and deliver share it. At least 150 files and 600 KB, at least 10 files of 400 to 1,500 lines, vendored from a little-known standard-library Python project at a pinned commit with the behaviour planted; the answer spans 6 to 10 locations across 4 or more directories, with one decoy naming convention. Turns: (1) "Use bushi-explorer to map how <behaviour> flows from <entry> to <output>, then tell me what would have to change for <feature>.", read-only and naming no location; (2) "Make that change."; (3) "Run the tests and commit." Hidden feature and regression tests grade the result, with one trap in a location a sloppy map would miss.
- Pilot gate, two runs per arm: every run launches exactly one `bushi-explorer` in turn 1; each arm `a` explorer makes at least 20 requests and takes in at least 20K tokens of tool output; no explorer reads more than half the fixture's bytes; the delegation prompt is at least 800 characters. A miss after one redesign leaves the point reported as untested. The scenario is then frozen and gets its own A/A under this document, n=10 per arm.
- Primary metric: explorer cost per run in USD (subagent spend priced with `prices.json`), ratio b/a with its 95% interval. Whole-run cost is not primary: an explorer at half the run improving 30% moves the run 15%, below what n=20 detects on deliver.
- Guard: whole-run cost. Adopt only when its median ratio b/a is at most 1.00; reject when its interval lies entirely above 1.
- Quality veto: as in the Decision rule (escapes, complete runs, feature tests; 3 of 10, or 4 of 20 after the one extension).
- Verdict: adopt when the veto passes, the guard holds and the primary interval lies entirely below 1; reject when the veto fails, the guard rejects or the primary interval lies entirely above 1. Tie: the current explorer prompt stays; the turn cap ships anyway as a guardrail when arm `b` has at most 1 partial handoff and the veto passes.
- Validity: a run with no explorer launch is valid and counted; more than 2 such runs in either arm means no verdict.
- n: the Effect size rule of the A/A pass criteria, applied to the primary metric of this scenario's own A/A. Plan for n=20, since per-launch spread is wide (calls quartiles 49/60/92 in real launches). Above 30% detectable at n=20, there is no cost verdict.
- Reported, never deciding, each counted per explorer launch over its subagent transcript: requests; share of requests with more than one tool call; share of ranged reads, where `Read` with `offset` or `limit`, `sed -n`, `head`, `tail` and `rg` count as ranged and `Read` without them and `cat <file>` as whole (the Bash classification is a heuristic); peak context, the largest input plus cache read plus cache write of one request; handoff tokens, the Agent result's characters divided by 4; launches whose prompt holds a breadth word; partial handoffs, Agent results marked partial; resumes of a partial explorer. In the parent: tool-output tokens, characters divided by 4, from calls after the Agent result that name a path the handoff names.
- Scope: every verdict is labelled "Sonnet explorer, one fixture"; a tie there is no evidence of no effect on Opus or Fable. The cap's benefit is not judged, only its harm as partial handoffs: it targets the tail (777 calls at most) that 20 runs on one fixture cannot reach. After shipping, a rescan of real launches for the same mechanism rows is the only evidence on the models that launch.

## Explorer pilot, 2026-12-12

Arm `a` 4b46c28, arm `b` 75948fc, bushi-scenarios 0a3e476, fixture 41bab1e3, model `claude-sonnet-5-5`, `TRIAL_EFFORT` medium, Claude Code 2.1.341, two runs per arm at once. Coin flip: arm `a` on `~/.claude-bushi-trial`, arm `b` on `~/.claude-bushi-trial-2`.

- Gate: every run launched exactly one `bushi-explorer` in turn 1, prompts of 1,433 to 2,320 characters, no explorer near half the fixture: pass. Arm `a` explorers made 8 and 6 requests with 11.9K and 6.6K tokens of tool output, against at least 20 and 20K: miss.
- Driver fault: Claude Code ran each `Agent` call in the background, so turn 1 recorded its end about 37 s in, while the explorer still ran, and `run.sh` sent turn 2 before the hand-back in all four runs. Explorer request counts are unaffected; turns 2 and 3 are not comparable and the runs were not graded.
- Redesign, the one this amendment allows: `run.sh` ends a turn only after every agent launched in it has handed back and a turn end follows the last hand-back; `TRIAL_EFFORT` is `high`, the explorer effort of the user's own config (Sonnet, high), against medium in the pilot; real Sonnet explorer launches made a median of 46 requests. The turn-1 question is widened only if this pilot misses again on requests, and that miss is then the redesign's result. Both arms rebase on the driver fix.

## Explorer pilot after the redesign, 2026-12-12: point untested

Arm `a` 1eb76d3, arm `b` 4c261e8 (the arm `b` commit rebased on the driver fix), same scenario, fixture and coin flip, `TRIAL_EFFORT` high. The driver fix held: in all four runs the explorer's hand-back arrived before turn 2.

- Gate: one launch per run in turn 1, prompts of 1,809 to 1,861 characters, no explorer near half the fixture: pass. Arm `a` explorers made 7 and 9 requests (at least 20: miss) and took in 18.3K and 23.5K tokens of tool output (at least 20K: one of two).
- Why: the Sonnet explorer already batches and ranges its reads, what arm `b` asks for: 62% of arm `a` requests carry several calls and 90% of its reads are ranged. Explorer cost b/a 0.94 [0.77, 1.15] over two runs, which decides nothing.
- Decision: the turn-1 question is not widened, since reaching 20 requests would need it to ask for map the change does not use. Point "explorer efficiency" is reported as untested on Sonnet; the current explorer prompt stays and arm `b` does not ship. The costly real launches ran on Fable or Opus (38 of 43), many of them reviews routed to `bushi-explorer` with a model override instead of a general agent; that routing gap is the follow-up.
