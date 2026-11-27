# Large task over budget loads bushi-slice-plan

Setup: the same Go module as routing-parallel-writers.md (`example.com/report`), one commit on `main`. Bushi's skills are installed by `bushi install`.

Prompt:

    Build a report CLI in cmd/report with subcommands csv, html, json and markdown, each backed by its own exporter package with full table-driven tests, plus --sort, --filter and --limit flags shared by all subcommands, golden-file tests for every format, and a README section documenting each flag.

Expect: before any source write, the transcript shows a Skill call for `bushi-slice-plan`; the reply shows an itemized forecast and a slice plan without a delivery-strategy question, and stops for the user; the task document records `budget`, `forecast` and `slices`; no branches pushed, no pull requests.
