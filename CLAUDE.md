# Bushi

## Tests

- Run tests only through `scripts/test.sh`, never with `go test` directly: not `go test ./...`, not one package, not a focused `-run`, not `-update`. A plain `go test` on `internal/agents/claude` runs its tests one at a time and takes about five minutes; the script gives each test its own process and skips the ones a change cannot affect.
- Run `scripts/test.sh` with no arguments while iterating and once before each commit: it runs only the tests whose code or files changed since they passed, and says how many it skipped. CI runs every test. `scripts/test.sh -run REGEX` and `scripts/test.sh ./internal/<package>` narrow it further. Use `scripts/test.sh --all` only when what changed is outside the repository, such as an environment variable or a tool other than Go, git or node.
- To regenerate a golden file or watch one test fail first, still run `scripts/test.sh` and read the failing test in its output; ask the user before running `go test` for anything the script cannot do.

## Skills

- Change a skill (any `SKILL.md` or its `references/`) only through the `skill-improver` skill when it is installed, and create a new one through `skill-creator`; Bushi's content tests and section layout win where they differ.
