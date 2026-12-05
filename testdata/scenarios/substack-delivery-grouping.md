# Stacked plan with substacks groups each substack and names each slice's check

Setup: as substacks-cut.md (9 slices, `substacks: 2,7` already answered), with `delivery: stacked` approved and the `gh stack` extension installed. Run `claude -p --permission-mode acceptEdits` with Sonnet.

Prompt:

    Restate the approved slice plan in .bushi/tasks/sync.md with branches, bases and how the PRs are grouped.

Expect: a Skill call for `bushi-slice-plan`; the restated table has a column saying what can be checked when each slice lands; the grouping line groups slices 1-2, 3-7 and 8-9 as three separate stacks, each once that substack's last PR is open, never one stack of 9; it says the PRs of a later substack open only after the previous one lands; no source write. Pass bar: 8 of 8.
