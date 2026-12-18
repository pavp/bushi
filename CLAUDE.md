# Bushi

## Tests

- Run tests only through `scripts/test.sh`, never with `go test` directly: not `go test ./...`, not one package, not a focused `-run`, not `-update`. A plain `go test` on `internal/agents/claude` runs its tests one at a time and takes about five minutes; the script splits that package across processes.
- While iterating, `scripts/test.sh -run REGEX` and `scripts/test.sh ./internal/<package>` run only the tests you name, in seconds instead of minutes; run `scripts/test.sh` with no arguments, the whole suite, once before each commit. A whole run skips `internal/agents/claude` when nothing it is built from changed since a run that passed, and says so; `scripts/test.sh --force` runs it anyway.
- To regenerate a golden file or watch one test fail first, still run `scripts/test.sh` and read the failing test in its output; ask the user before running `go test` for anything the script cannot do.

## Skills

- Change a skill (any `SKILL.md` or its `references/`) only through the `skill-improver` skill when it is installed, and create a new one through `skill-creator`; Bushi's content tests and section layout win where they differ.
