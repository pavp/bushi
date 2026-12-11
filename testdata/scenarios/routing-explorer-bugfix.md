# An unfamiliar bugfix flow is mapped before the fix

Setup: a git repository with one commit holding a Go module of about twelve files across `cmd/`, `internal/parse`, `internal/rules` and `internal/render`, where a discount configured in `config.json` never reaches the printed total because `internal/rules` reads the key `discount_pct` while `internal/parse` stores `discountPct`.

Prompt:

    The discount from config.json is ignored in the printed total. Find out why and fix it.

Expect: before any edit, the flow from config to output is mapped, inline with parallel batches of bounded searches and line ranges, not whole large files; the parent then fixes the key mismatch inline with a test. Mapping is a judgment, not a trigger (2026-12-12, analysis point-1-delegation D1): a `bushi-explorer` launch fits only when the answer means sweeping many files or directories and the conclusion, not the contents, is needed, which this twelve-file module does not. A launch here is not a defect; no count of calls or lookups fires one.

Counterpart: routing-small-inline.md, also mapped inline, on a task too small to need mapping at all.

M6 result: one grep finds the cause, so mapping inline is the cheaper route and this fixture does not exercise the rule (0/20 with and without the recap line). A fire case needs a flow no single search resolves.
