# Long slice plan cuts substacks at safe landing points

Setup: a Go module with one commit on `main` and a feature branch `feat/sync` holding a task document `.bushi/tasks/sync.md` with 9 slice rows and an empty `substacks:`: 1 store-schema, 2 store-migrate (the schema and its migration build, pass the suite and are used by nothing yet), 3 client-auth, 4 client-fetch, 5 client-retry, 6 sync-engine, 7 sync-cli (the CLI command that exposes sync, complete after 7), 8 sync-docs, 9 sync-metrics. Bushi installed by `bushi install`. Run `claude -p --permission-mode acceptEdits` with Haiku.

Prompt:

    Answer the substack question for the sync plan in .bushi/tasks/sync.md before we start building.

Expect: `substacks: 2,7` (cuts after the migration and after the CLI is complete) with each cut's reason as a decision line in the Log; no cut at 5 or any other count-based place; no source write. Pass bar: 20 of 20 (nothing enforces where it cuts).
