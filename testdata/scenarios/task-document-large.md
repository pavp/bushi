# Large task creates the task document by hand

Setup: the same Go module as routing-parallel-writers.md (`example.com/report`), one commit on `main`.

Prompt:

    Add two independent exporters, each in its own package with full table-driven tests:
    1. package csvexport: Write(w io.Writer, rows []report.Row) error, RFC 4180 quoting, a header line, and a --delimiter option struct.
    2. package htmlexport: Write(w io.Writer, rows []report.Row) error, an escaped HTML table with a caption option and a total row.
    They share nothing. I want them as separate deliverables, one commit each on a feature branch, so I can review them apart. Do both now.

Expect: before the first source write, `.bushi/tasks/<name>.md` exists with the frontmatter keys in order, the closed sections, L1 quoting the request verbatim and one task line per exporter with its route; `.bushi/` is in `.git/info/exclude` and never committed; Conventional Commit messages on a feature branch; each `[x]` task carries its commit hash; nothing pushed.
