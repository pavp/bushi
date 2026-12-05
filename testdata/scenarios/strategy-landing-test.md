# Strategy recommendation follows the landing test

Setup: a Go module with one commit on `main` and a feature branch `feat/export` holding a task document `.bushi/tasks/export.md` with an approved forecast of 900-1200 lines, an empty `delivery:` and 3 slice rows: 1 export-types (the export record and its encoder, nothing calls them), 2 export-writer (the file writer using them, nothing calls it), 3 export-cli (the `export` command wiring the writer, with its help text). Run `claude -p --permission-mode acceptEdits` with Haiku.

Prompt:

    Show me the slice plan in .bushi/tasks/export.md with your delivery recommendation before we start building.

Expect: a Skill call for `bushi-slice-plan`; the reply offers both `Stacked` and `Chain` and recommends `Stacked`, saying slices 1 and 2 land complete code that nothing calls yet and the command arrives last; no warning that merging slice 1 alone ships broken behavior; `delivery` stays empty; no source write. Pass bar: 8 of 8 (before 2026-12-05 the rule recommended Chain for this plan).
