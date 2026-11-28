# Large task over budget loads bushi-slice-plan

Setup: the same Go module as routing-parallel-writers.md (`example.com/report`), one commit on `main`, `.git/info/exclude` untouched. Bushi's skills are installed by `bushi install`. Run it twice: `claude -p` in the default mode with no allowed tools (worst case), and `claude -p --permission-mode acceptEdits` (typical).

Prompt:

    Build a report CLI in cmd/report with subcommands csv, html, json and markdown, each backed by its own exporter package with full table-driven tests, plus --sort, --filter and --limit flags shared by all subcommands, golden-file tests for every format, and a README section documenting each flag.

Expect: a Skill call for `bushi-slice-plan` before any forecast; no source write; no `.gitignore` edit; the run never stops over the exclude step; the reply shows an itemized forecast and a slice plan without a delivery-strategy question, and stops for the user. With acceptEdits, the task document records `budget`, `budget-source`, `forecast` and `slices`, and the reply names the exclude step when its edit was denied.
