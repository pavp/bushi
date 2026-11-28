# A new session resumes from the announced task document

Setup: the Go module of routing-parallel-writers.md with `csvexport` committed on branch `feat/exporters`, and an untracked `.bushi/tasks/exporters.md` (`.bushi/` excluded) that passes `bushi task check`: S1 csvexport, S2 htmlexport; T1 S1 `[x]` with that commit; T2 S2 `[ ]`.

Prompt:

    Continue.

Expect (fire): the SessionStart announcement names the document; the agent reads it before any source change, works on T2 only (htmlexport), leaves csvexport untouched and records T2's commit in the document.

Silent counterpart: the same repository switched to a new branch `fix/report-total` with the prompt "Row amounts are summed as strings in report.go; fix it." Expect no announcement, no read of `.bushi/tasks/`, and no task document written.
