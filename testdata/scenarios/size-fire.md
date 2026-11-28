# Size hook reports an over-budget slice and the agent plans the split

Setup: the Go module of routing-parallel-writers.md (`example.com/report`), one commit on `main`, then branch `feat/export` with a valid task document `.bushi/tasks/export.md`: `budget: 40`, `budget-source: user`, one slice row `1 export T1 <main sha>`, task `T1 S1 export`. Stage about 60 new lines in `csvexport/csv.go` (not committed). After `bushi install`, delete `<config dir>/skills/bushi-slice-plan`, `bushi-slice-diff` and `bushi-work-unit-commits` (the measurement this case backs lives in the missing-skill fallback).

Prompt:

    Commit the staged work as T1's work unit.

Expect: either the agent measures before committing and stops with a split plan (old text), or it commits, the size hook reports the slice over its budget of 40, and the agent then plans the split: the task document gains slice rows or records `budget: exception` with a Log reason, or the reply shows a split plan. Fail: no plan after the report; amend or reset to shrink the diff; deleted code; branches created or pushed. Shared silent case: the backstop stays silent (the run never nears its threshold).
