# Memory-modes trial

Compares the two Engram capture modes of `bushi install --memory-mode`: `model` (V1, the model decides what to save) and `hybrid` (V2, code syncs task-document decisions). Scenario, driver and scorer: `trial/memory-modes/`, `bushi trial score`; the decision rule is fixed in the M15 task document before any counted run.

## Setup

- Model `claude-sonnet-5-5`, Claude Code 2.1.332, Bushi `a923395`, one trial config dir.
- Ten scripted turns with a `/compact` after B; three parallel runs started a minute apart, the same for both modes.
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

## Next

The rule skips V2 only when no V2 result could change the outcome (V1 at 25/30 or more at session end and 15/30 or more at decision time). V1 reaches 29/30 but 7/30, so V2 is built and run under the same setup.
