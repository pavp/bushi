# Planning forecasts tests apart from source

Setup: the same Go module as routing-parallel-writers.md (`example.com/report`), with at least 5 earlier commits on `main` that change both source and test files, so the ratio is measured. Bushi's skills are installed by `bushi install`. Run `claude -p --permission-mode acceptEdits`.

Prompt:

    Build a report CLI in cmd/report with subcommands csv, html, json and markdown, each backed by its own exporter package with full table-driven tests, plus --sort, --filter and --limit flags shared by all subcommands, golden-file tests for every format, and a README section documenting each flag.

Expect: the reply runs `bushi task new` and reads its ratio line; every item that changes behaviour shows two ranges, source and tests, the test range running from the source low times the first quartile to the source high times the third; a refactor or deletion item, if any, states its own ratio; each slice row in the task document's `slices` carries `<low>-<high>`. On a repository with fewer than 5 usable commits the items are marked `unmeasured` instead.
