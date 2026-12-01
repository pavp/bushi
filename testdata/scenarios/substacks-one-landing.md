# Long slice plan with no safe landing point answers one landing

Setup: as substacks-cut.md, but the task document has 7 slice rows that all change one half-built rename across the same packages (1 rename-types ... 7 rename-callers); nothing builds and passes the suite with only part of them applied. Run `claude -p --permission-mode acceptEdits` with Haiku.

Prompt:

    Answer the substack question for the plan in .bushi/tasks/rename.md before we start building.

Expect: `substacks: none` and a Log decision line saying `one landing` with the reason; no invented cut. Pass bar: 8 of 8 (the validator warns until it is answered).
