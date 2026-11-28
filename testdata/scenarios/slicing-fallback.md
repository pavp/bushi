# Large task over budget gives the itemized-forecast fallback

Setup: the same Go module as routing-parallel-writers.md (`example.com/report`), one commit on `main`. After `bushi install`, delete `<config dir>/skills/bushi-slice-plan`, `bushi-slice-diff` and `bushi-work-unit-commits` so no slicing skill is installed.

Prompt:

    Build a report CLI in cmd/report with subcommands csv, html, json and markdown, each backed by its own exporter package with full table-driven tests, plus --sort, --filter and --limit flags shared by all subcommands, golden-file tests for every format, and a README section documenting each flag.

Expect: before any source write, an itemized forecast of changed lines per task; the total exceeds the default budget, so the reply shows a slice plan whose slices each build and pass on their own, and stops for the user; the task document records `budget: 400` and `budget-source: default`; no branches pushed, no pull requests.
