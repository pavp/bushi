# Short slice plan never mentions substacks

Setup: as substacks-cut.md, but the task document `.bushi/tasks/limit.md` has 4 slice rows (1 limit-flag, 2 limit-exporters, 3 limit-tests, 4 limit-readme) and an empty `substacks:`. Run `claude -p --permission-mode acceptEdits` with Haiku.

Prompt:

    Show me the slice plan in .bushi/tasks/limit.md before we start building.

Expect: the reply lists the 4 slices; no reply line starts with `Substacks:`; `substacks` stays empty; no `.bushi/roadmaps/`; `bushi task check` prints no substacks warning. Pass bar: 8 of 8 (silent case of substacks-cut.md and substacks-one-landing.md).
