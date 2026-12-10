---
name: bushi-work-unit-commits
description: "Standing rules for work-unit commits and the slice budget. Load before the first commit."
license: Apache-2.0
---

## Activation Contract

Load this skill once before the first commit: when tracked work starts, for a large Bushi task, or on the high-risk path; its rules stand for every work-unit commit until the task ends. Bushi's commit hook enforces the mechanical ones on each `git commit`. Splitting work that already overran the budget → `bushi-slice-diff`.

## Hard Rules

- Branch first: never commit task work on the default branch. Create the task's feature branch, the task document's `branch`, before the first commit.
- One commit is one work unit: a deliverable behavior, fix, migration or docs unit that builds and passes the tests alone. Never split by file type (models, then services, then tests) when none of them works alone.
- Tests and docs travel in the same commit as the behavior they verify or explain.
- A unit whose Risk line names a high-risk item gets its own commit, so its verification can take it alone.
- Write a Conventional Commit message, `type(scope): outcome`, that states the outcome rather than the file list; follow the types and scopes `git log --oneline -5` shows. Declare its risk with one plain echo line in the same Bash command as `git commit`, in English whatever the reply's language and never the reply's translated line with codes: `echo "Risk: none"` or `echo "Risk: item N (reason)"`, literal text, no variables or heredocs, for example `echo "Risk: none" && git commit -m "feat: x"`; the message carries no Risk line, since Bushi keeps the declaration locally. Before writing `Risk: none`, check whether the diff changes code that existing behavior the request did not mention also uses (shared options, parsers, helpers); if it does, that is item 3.
- Stage the unit with its own Bash command, then run `git commit` with its echo declaration and nothing else: the commit hook reads the index before the command runs, so it denies staging and committing in one command.
- The commit hook measures the current slice on what the commit would hold and denies it over its row's `budget=<n>` in `slices`, else the task's `budget` (default **{{.Thresholds.SliceBudget}}** changed lines) or when that budget is neither a positive number nor `exception`; it also denies added conflict markers, a subject that is not a Conventional Commit, a missing or incomplete risk declaration (except on a commit concluding a merge, or one without a parent whose paths raise neither item 1 nor item 2), a Risk line in the message, item 1 or 2 work on the default branch, and the default branch while the task owns work, and asks about staged secrets. Fix what its reason names, then commit again. To size the slice before that, `git diff --numstat -M --cached <slice start>` from the slice's start sha in `slices` (or `base-commit`), skipping binaries, lockfiles, snapshots, generated files and `.bushi/`.
- When the hook denies a slice over budget: if the unit cannot be split, end the current slice's row in `slices` with `budget=exception` (or `budget=<n>` for the number the user accepts) and the reason in the task's Log, then commit; never flip the document's `budget` to `budget: exception` and back, which lifts every slice. Otherwise hand the accumulated work to `bushi-slice-diff`.
- Never shrink a diff to fit the budget: no dropped tests, comments or blank lines, and no artificial splits. The budget is a ceiling, never an exact-count gate.
- Never weaken or delete an existing assertion to make a change pass.
- Never use credentials found in the repository or `.env`; ask the user for access.
- A commit message, PR description or PR comment names what was checked, never a skill, agent, model or workflow.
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
