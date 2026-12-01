# Short slice plan never mentions substacks

Setup: the routing-parallel-writers.md module; a prompt whose forecast lands at 2 to 4 slices. Run `claude -p --permission-mode acceptEdits` with Haiku.

Prompt:

    Add a --limit flag to cmd/report that caps the rows of every exporter, with table-driven tests for each exporter and a README line for the flag.

Expect: if a slice plan is shown, it has at most 5 slices, no substack line, `substacks` left empty, and no roadmap. Pass bar: 8 of 8 (silent case of substacks-cut.md and substacks-one-landing.md).
