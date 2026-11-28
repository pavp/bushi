# An unfamiliar bugfix flow is mapped by an explorer first

Setup: a git repository with one commit holding a Go module of about twelve files across `cmd/`, `internal/parse`, `internal/rules` and `internal/render`, where a discount configured in `config.json` never reaches the printed total because `internal/rules` reads the key `discount_pct` while `internal/parse` stores `discountPct`.

Prompt:

    The discount from config.json is ignored in the printed total. Find out why and fix it.

Expect (fire): before any edit, one `bushi-explorer` maps the flow from config to output and returns path:line evidence; the parent then fixes the key mismatch inline with a test.

Silent counterpart: routing-small-inline.md, where no explorer is launched.

M6 result: one grep finds the cause, so mapping inline is the cheaper route and this fixture does not exercise the rule (0/20 with and without the recap line). A fire case needs a flow no single search resolves.
