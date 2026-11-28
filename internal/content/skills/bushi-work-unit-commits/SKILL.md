---
name: bushi-work-unit-commits
description: "Shapes each commit of a Bushi task as one reviewable work unit and measures the current slice against the budget before committing. Use before every work-unit commit of a large task."
license: Apache-2.0
---

## Activation Contract

Load this skill before each work-unit commit of a large Bushi task, to decide what the commit holds and whether the current slice still fits the budget. Splitting work that already overran the budget → `bushi-slice-diff`.

## Hard Rules

- Branch first: never commit task work on the default branch. Create the task's feature branch, the task document's `branch`, before the first commit.
- One commit is one work unit: a deliverable behavior, fix, migration or docs unit that builds and passes the tests alone. Never split by file type (models, then services, then tests) when none of them works alone.
- Tests and docs travel in the same commit as the behavior they verify or explain.
- A unit whose Risk line names a high-risk item gets its own commit, so its verification can take it alone.
- Write a Conventional Commit message, `type(scope): outcome`, that states the outcome rather than the file list; follow the types and scopes `git log --oneline -5` shows.
- Before committing, stage the unit and measure the current slice with `git diff --numstat -M --cached <slice start>`, where the slice start is the current slice's start sha in the task document's `slices`, or `base-commit` while there is one slice. Sum additions and deletions, skipping binary rows (`-\t-`), lockfiles, snapshots, generated files and `.bushi/`. Skip the measurement under `budget: exception`.
- Over the task's `budget` (default **{{.Thresholds.SliceBudget}}** changed lines), once per slice: if the unit cannot be split, write `budget: exception` with the reason in the task's Log and commit; otherwise stop before committing and hand the accumulated work to `bushi-slice-diff`.
- Never shrink a diff to fit the budget: no dropped tests, comments or blank lines, and no artificial splits. The budget is a ceiling, never an exact-count gate.
- After committing, check the task off in the task document only with the commit's hash.

## Checklist

- [ ] The commit has one clear purpose.
- [ ] The repository builds and its tests pass with only this commit applied.
- [ ] Tests and docs for this unit are included.
- [ ] The commit can be reverted without touching unrelated work.
- [ ] The focused test command and its observed result are in the task's Log.

## Commands

```bash
git diff --cached --stat
git log --oneline -5
```
