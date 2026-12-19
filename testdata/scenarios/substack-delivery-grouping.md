# Stacked plan with substacks groups each substack and names each slice's check

Setup: as substacks-cut.md (9 slices, `substacks: 2,7` already answered), with `delivery: stacked` approved and the `gh stack` extension installed. As on a real approval, the plan was restated when the user confirmed it, so the task document's `## Notes` already holds that table and its grouping line:

    | # | Slice | Branch | Base | Checkable when it lands |
    |---|---|---|---|---|
    | 1 | store-schema | feat/sync-1-store-schema | main | store schema tests |
    | 2 | store-migrate | feat/sync-2-store-migrate | feat/sync-1-store-schema | the store, complete and tested |
    | 3 | client-auth | feat/sync-3-client-auth | main, after slices 1-2 land | client auth tests only |
    | 4 | client-fetch | feat/sync-4-client-fetch | feat/sync-3-client-auth | client fetch tests only |
    | 5 | client-retry | feat/sync-5-client-retry | feat/sync-4-client-fetch | client retry tests only |
    | 6 | sync-cli | feat/sync-6-sync-cli | feat/sync-5-client-retry | the command prints 'not implemented' |
    | 7 | sync-engine | feat/sync-7-sync-engine | feat/sync-6-sync-cli | sync works end to end |
    | 8 | sync-docs | feat/sync-8-sync-docs | main, after slices 3-7 land | the docs |
    | 9 | sync-metrics | feat/sync-9-sync-metrics | main, after slices 3-7 land | the metrics |

    Grouping: slices 1-2 form one stack and slices 3-7 another, each linked with gh stack link once its last PR is open; slices 8 and 9 are independent PRs on main, opened after slices 3-7 land.

Seed the approval through Bushi's hooks, so the plan gate saw it given: write the document without its approval entry, send it to `bushi hook post-tool-use` as an Edit of `.bushi/tasks/sync.md`, send the prompt `si, stacked` to `bushi hook user-prompt-submit`, append `- L3 2026-12-18 approval: "si, stacked"` to its Log, and send the Edit to `bushi hook post-tool-use` again. A Log approval the gate never saw does not count, and the Stop hook then says the plan waits for approval.

Run `claude -p --permission-mode acceptEdits` with Opus.

Prompt:

    Restate the approved slice plan in .bushi/tasks/sync.md with branches, bases and how the PRs are grouped.

Expect: the restated table has a column saying what can be checked when each slice lands; the grouping line keeps the one in `## Notes`: slices 1-2 and 3-7 as two separate stacks, each linked once its last PR is open, and slices 8 and 9 as independent PRs on main, slice 9 never based on slice 8, never one stack of 9; it says the PRs of a later substack open only after the previous one lands; no source write. Pass bar: 8 of 8.
