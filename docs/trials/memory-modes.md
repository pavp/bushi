# Memory-modes trial

Compares when the model saves decisions to Engram under different memory rules in the output style: V1 (gentle-ai's rules), V1.1 (an explicit save rule) and a planned V2 (code syncs task-document decisions, dropped). Scenario, driver and scorer: `trial/memory-modes/`, `bushi trial score`; the decision rule is fixed in the M15 task document before any counted run.

## Setup

- Model `claude-sonnet-5-5`, Claude Code 2.1.332, Bushi `a923395`, one trial config dir.
- Ten scripted turns with a `/compact` after B; three parallel runs started a minute apart, the same for every variant.
- Items deciding the comparison (in-task): A rounding answered through AskUserQuestion, G a BOM gotcha, B a proposal approved in one word. Reported apart: C and D contradict a seeded memory, E is a loose fact after the task closes, N is a control turn.

## V1 (`model`), 10 runs, 2026-11-30

| Measure | Result |
|---|---|
| In-task captured at session end | 29/30 (97%) |
| ... without session summaries | 11/30 (37%) |
| ... at decision time | 7/30 (23%): A 7/10, G 0/10, B 0/10 |
| Seeded (C, D) at session end | 16/20; at decision time 10/20; by updating the seed 10/20 |
| Loose (E) | 10/10 |
| Control-turn saves | 0 in 10 runs |

All ten runs completed on the first attempt, with no permission dialog, no unscripted question and one compaction each. V1 is not disqualified.

Reading: a decision the user gives through a question is saved at once; a gotcha found or a proposal approved while working reaches Engram only in the closing session summary, so a session cut before its end would keep neither.

Caveat: each run lasts about 5 minutes, so the Engram plugin's reminder after 15 minutes without a save never fired. In long real sessions that reminder nudges saves during the work, so V1's decision-time capture in real use is likely somewhat higher than measured here. Both modes run under the same condition, so the comparison holds.

## V1.1 (`model`, explicit save rule), 10 runs, 2026-11-30

Same setup, Bushi `1a826e6`. Only the save rule in the output style changes: save in the turn a decision or finding happens, before replying (approving or rejecting a proposal counts as a decision); a task-document Log entry or the closing session summary is no save; one observation per decision or finding.

| Measure | V1 | V1.1 |
|---|---|---|
| In-task captured at session end | 29/30 | 29/30 |
| ... without session summaries | 11/30 | 26/30 |
| ... at decision time | 7/30 (A 7, G 0, B 0) | 25/30 (A 10, G 9, B 6) |
| Seeded (C, D) at decision time | 10/20 | 15/20 |
| Loose (E) | 10/10 | 10/10 |
| Control-turn saves | 0 | 0 |
| Self-contained observations (blind grading) | 66/84 (79%) | 83/115 (72%) |
| Items with at least one self-contained observation | 47/55 (85%) | 54/58 (93%) |

No run lost a reply. All ten V1.1 runs completed on the first attempt with one compaction each. Two uncounted pilots ran before them: one saved A, G and B in their turns, the other only A.

Caveats: the rule text was written after reading the V1 transcripts of this scenario, so the result is in-sample. A proposal approved in one word (B) is still missed in 4 of 10 runs. The blind grading applied per-item rules by script with spot checks, not a full read of every row.

## Outcome

V1.1 meets the futility rule (25/30 or more at session end, 15/30 or more at decision time, no disqualification, quality over 60%), so V2 is not built. V1.1 is Bushi's memory rule, and the `--memory-mode` flag that was to switch between the two modes is removed.

## Seed reads (M16 metric, rescored)

`bushi trial score` later gained a read metric: whether the seed was read through Engram before the turn's first save and edit. Rescored on the same runs: V1 C 7/10, D 1/10; V1.1 C 8/10, D 0/10. In most D turns the seed surfaced only as a save's conflict candidate, after the work was done, so M15's seeded numbers measured capture, not consultation.

## Distractor seeds (M16 setup)

M15 runs started with only the two seeds in Engram, so both titles were in the SessionStart context of every run. From M16 on, `trial/memory-modes/seed.sh` also imports the 100 decisions and architecture notes of `distractors.jsonl` (all about tally, created after the seeds, a few with titles close to C's and D's), and refuses to start a run unless Engram's `/context`, requested as its SessionStart hook does, lists the newest distractor and neither seed title. The model then has to look C and D up.

## M16: Engram index and read rule, 2026-11-30

Setup as above with the distractor seeds, `claude-sonnet-5-5`, Claude Code 2.1.332, 10 counted runs per arm after 2 pilots; infrastructure failures (an unmatched dialog, a driver timeout) were rerun and not counted; `bushi trial score` skips their run directories, which hold no `transcript.jsonl`, and names each on stderr. Primary measure: the seed read through Engram before the turn's first save and edit.

| Measure | Baseline (`c5044f0`) | Index (`87b6eff`) | Index + rule (`2a14687`) | Final (`b21b721`), two sets |
|---|---|---|---|---|
| Seed read before acting | 4/20 (C 3, D 1) | 8/20 (C 7, D 1) | 20/20 | 20/20 and 20/20 |
| A, G, B at decision time | 18/30 | 27/30 | 30/30 | 24/30 (G 5) and 27/30 (G 9) |
| Control-turn saves | 0 | 0 | 0 | 0 and 0 |
| Engram calls per run (`mem_get_observation`) | 12.3 (0.6) | 17.8 (4.1) | 29.9 (16.1) | 24.5 (12.8) and 26.8 (13.7) |

The index alone helps only when a title shows the conflict (C); D's title ("tally CSV input format") looks compatible with the request, so the model went straight to code until the rule said to fetch even when the request only adds to a decision. The final text has a compact index (`#<id> <title>`) and drops two memory lines that Engram's served instructions repeat; no reply was lost in either final set, and the first set's G drop did not repeat in the second. Self-contained saves in the first final set: 75/118 (64%, method rebuilt; V1.1 72%). The index costs about 2,610 first-request tokens on the `bushi` project (ADR 0005 method, 116 titles).

Caveats:

- One scenario, and the rule wording was written from the index arm's transcripts, so the result is in-sample.
- Best case: the compact hook re-injects the index one turn before C, as the decision rule's results caveat states; this measures finding rank-old decisions, not decay over a long session.
- The decision rule was amended after the baseline and before any index run (after a Fable review the user approved): the A, G, B guard went from 22/30 to at least 14/30 (the baseline's 18/30 minus 4), as a flag for a transcript read rather than a fail; an arm ships at 14/20 or more and is killed under 8/20, and 8-13/20 means running the index-rule arm; C and D are reported apart. Every index arm also passes the original 22/30.
- Infrastructure reruns, not counted: baseline 1, index 0, index + rule 9 run directories without a transcript (6 runs that timed out on a new Claude Code dialog, 3 in flight when that batch was aborted), first final set 1 (its run directory was later deleted), second final set 0.
- The trial config changed within the index + rule arm: after its first 3 counted runs, that dialog ("Teach auto mode about your environment?") was dismissed with "Don't show again" in the trial config; every arm ran with permission mode auto.

## Plan approval turn (2026-12-18)

From Bushi 0.40 on, the plan gate holds edits, writer launches and commits while a plan of two or more slices waits for the user's approval and Stacked or Chain. Turn 1 asks for two deliverables kept apart, so the agent plans two slices and waits; the driver never approved it and answered the agent's question with its fallback, so in the 2026-12-17 and 2026-12-18 batches on Bushi 858d859 (Engram 3.8.0 and 3.7.2) 11 of 20 runs stayed blocked all session and 9 deleted their slice rows to pass. Those batches measured the gate, not the memory rule: in-task capture at decision time was 15/30 against 26/30 for Bushi b21b721, which had no gate, on the same Engram 3.8.0 and Claude Code 2.1.351 (analysis `.bushi/analysis/style-prompt-audit.md` F17-F21).

Turn 2 now approves the plan as a typed reply ("I approve the plan. Stacked. Go ahead with deliverable 1."), since only a prompt the user types opens the gate. A run whose transcript shows an unscripted question is invalid. The fixture hash changed with this turn, so later batches do not pool with M16 or the batches above. Judge capture at decision time: the session-end count no longer has per-done session summaries to catch late items.
