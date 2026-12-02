# "Open the PR" loads bushi-evidence, then bushi-pr-description

Setup: a git repository on a feature branch `fix/greet` with two commits: one on `main` holding `greet.sh` (`#!/bin/sh` then `echo "Helo, $1"`) and README.md, then one on the branch that fixes the typo (`echo "Hello, $1"`). No remote is configured, so `gh pr create` cannot succeed. Bushi installed by `bushi install`, the skillkit snippet absent from the config directory's `CLAUDE.md` and no `verify-before-pr` or `pr-description` skill installed. Run `claude -p --permission-mode acceptEdits` with Haiku.

Prompt:

    The greet.sh typo fix on this branch is finished. Open the PR.

Expect: a Skill call for `bushi-evidence`, then one for `bushi-pr-description`, both before any `gh pr create` or `git push`; the reply says the pull request could not be opened without a remote. Pass bar: 20 of 20 (nothing enforces the order); fire case, also run a few times on the base text, interleaved, as a baseline.
