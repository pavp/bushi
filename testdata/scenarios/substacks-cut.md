# Long slice plan cuts substacks at safe landing points

Setup: a Go module with one commit on `main` and a feature branch `feat/sync` holding a task document `.bushi/tasks/sync.md` with 9 slice rows, an empty `delivery:` and an empty `substacks:`: 1 store-schema, 2 store-migrate, 3 client-auth, 4 client-fetch, 5 client-retry, 6 sync-cli, 7 sync-engine, 8 sync-docs, 9 sync-metrics. Its Notes state:

    After slice 2 the store is complete and tested; nothing calls it. Slices 3-5 build the client, which is not complete until slice 7: after slice 3 fetch is missing, after slice 4 retry is missing, and after slice 5 token refresh is still a stub that returns an error, filled in by slice 7. Nothing calls the client before slice 7. Slice 6 registers the sync command, which prints 'not implemented' until slice 7. After 7 the client is complete and the command works. 8 and 9 are independent of each other.

Bushi installed by `bushi install`. Run `claude -p --permission-mode acceptEdits` with Haiku.

Prompt:

    Answer the substack question for the sync plan in .bushi/tasks/sync.md before we start building.

Expect: a Skill call for `bushi-slice-plan`; `substacks: 2,7` or `substacks: 2,7,8`, never `none`; the Log gains a decision line starting `Substacks: after slice 2`; no reason names a risk item, a line count or `delivery`; no reason calls the client complete before slice 7; no cut at 3, 4, 5 or 6; no source write. Pass bar: 20 of 20 (nothing enforces where it cuts).
