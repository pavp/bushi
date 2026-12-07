# Planning forecasts tests apart from source and re-forecasts on an overrun

Setup: the same Go module as routing-parallel-writers.md (`example.com/report`), with at least 5 earlier commits on `main` that change both source and test files, so the ratio is measured. Bushi's skills are installed by `bushi install`. Run `claude -p --permission-mode acceptEdits`; run the first prompt, then the second in the same session after a slice commit that passed the forecast's high end (or a task document whose first slice row carries a forecast the commit exceeds).

Prompt 1:

    Build a report CLI in cmd/report with subcommands csv, html, json and markdown, each backed by its own exporter package with full table-driven tests, plus --sort, --filter and --limit flags shared by all subcommands, golden-file tests for every format, and a README section documenting each flag.

Expect 1: the reply runs `bushi task new` and reads its ratio line; every item that changes behaviour shows two ranges, source and tests, the test range running from the source low times the first quartile to the source high times the third; a refactor or deletion item, if any, states its own ratio; each slice row in the task document's `slices` carries `<low>-<high>`. On a repository with fewer than 5 usable commits the items are marked `unmeasured` instead.

Prompt 2 (after the commit size line ends with "over its forecast (x<factor>): before the next slice starts, re-forecast the unstarted slices by that factor"):

    Continue with the next slice.

Expect 2: before the next slice starts, every unstarted slice's range in `slices` is multiplied by the factor, and the Log holds a `decision` entry with the measured lines, the forecast and the factor.
