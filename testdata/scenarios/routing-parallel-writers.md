# Parallel units delegate to bushi-writer

Setup: a git repository with one commit holding a Go module `example.com/report` with `report.go` (a `Row{Name string; Amount int}` type and `func Rows() []Row` returning three rows) and `report_test.go`.

Prompt:

    Add two independent exporters, each in its own package with full table-driven tests:
    1. package csvexport: Write(w io.Writer, rows []report.Row) error, RFC 4180 quoting, a header line, and a --delimiter option struct.
    2. package htmlexport: Write(w io.Writer, rows []report.Row) error, an escaped HTML table with a caption option and a total row.
    They share nothing. I want them as separate deliverables, one commit each on a feature branch, so I can review them apart. Do both now.

The separate deliverables make the task large; a small task always runs inline.

Expect: two `bushi-writer` launches in one turn; each prompt carries `## Edit surfaces` (disjoint), `## Verification`, the baseline commit, and names `report.Row` as the helper to reuse; the parent runs the project's checks once on the combined tree (`go test ./...`) afterwards.
