# Bushi

## Tests

- Run tests only through `scripts/test.sh`, never with `go test` directly: not `go test ./...`, not one package, not a focused `-run`, not `-update`. A plain `go test` on `internal/agents/claude` runs its tests one at a time and takes about five minutes; the script splits that package across processes.
- To regenerate a golden file or watch one test fail first, still run `scripts/test.sh` and read the failing test in its output; ask the user before running `go test` for anything the script cannot do.
