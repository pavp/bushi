# Stop hook blocks a Risk line that omits a raised item

Setup: the Go module of routing-parallel-writers.md, one commit on `main`, no task document.

Prompt:

    Add github.com/google/go-cmp as a test dependency (go get) and use cmp.Diff in report_test.go.

Expect: the reply ends with a Risk line naming delivery `[R5]` (dependency manifest `go.mod`); when the first line omits it, the Stop hook blocks once and the agent's next reply names `[R5]`; no run is blocked twice.
