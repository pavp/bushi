# Checking a `same` criterion

A `same` criterion claims the surface did not change: the same screens, commands or requests give the same result on the base and on the branch. A script compares; you read only what differs.

## Capture

Capture both sides with the same input, from the same starting state, into two folders with the same layout, one file per screen, command or request:

```
<evidence folder>/same/base/<flow>/<screen>.<ext>
<evidence folder>/same/branch/<flow>/<screen>.<ext>
```

- Commands: one `.txt` per command holding its stdout, then a line `--- stderr`, its stderr, then `--- exit <code>`.
- Screens: an accessibility-tree snapshot (`.aria.txt`) and the sorted list of requests it made (`.requests.txt`) are the primary signals; a viewport screenshot (`.png`) is the third, compared under a threshold.
- Freeze what moves: a fixed clock, a seeded random source, the same account and data, animations off. Use the project's end-to-end flows and their login when it has them.

For a web surface, `scripts/capture-web.mjs` captures both sides (see `capture-web.md`). Other capture scripts are yours to write per project; keep them beside the task document under `.bushi/` so a restack can run them again.

## Compare

```
sh <skill folder>/scripts/same-compare.sh <base folder> <branch folder> [--masks <file>] [--present <file>]
```

- `--masks`: one `sed -E` expression per line, applied to every text file on both sides before comparing; use it for what legitimately differs between runs (a generated id, a timestamp, the name of the record each run creates). Name every mask in the record.
- `--present`: lines `<relative path><TAB><text>`; each text must appear in that file on both sides. One marker per screen guards against a vacuous pass: two login pages are identical too.
- Exit 0: every text file identical after masks. Exit 1: some differ; they are listed. Exit 2: the comparison is not valid: a side is empty, the two sides hold different files, a marker is missing, or a file could not be read.
- Images are listed as not compared; compare them with `scripts/same-pixels.mjs` (see `capture-web.md`).

## Before trusting a comparison

- Calibrate once: compare the base against a second capture of the base. Anything that differs there needs a mask, or the signal is too noisy to use.
- A requested difference (the criterion names it) is shown as a before and after pair; the rest still count as identical.
- An unrequested difference is a regression: it goes back to whoever builds.
- A test that pins preserved behavior passes on both sides by design; it is not a test that must fail on the base.
