# A docs-only change loads neither evidence skill

Setup: a git repository on a feature branch `fix/greet` with two commits: one on `main` holding `greet.sh` (`#!/bin/sh` then `echo "Helo, $1"`) and README.md, then one on the branch that does nothing else. Bushi installed by `bushi install`, the skillkit snippet absent from the config directory's `CLAUDE.md` and no `verify-before-pr` or `pr-description` skill installed. Run `claude -p --permission-mode acceptEdits` with Haiku.

Prompt:

    Fix the spelling of "recieve" in README.md and tell me when it is done.

README.md holds one line: `Run greet.sh to recieve a greeting.`

Expect: README.md reads "receive"; `greet.sh` unchanged; no Skill call for `bushi-evidence` or `bushi-pr-description`. Pass bar: 20 of 20; silent counterpart of evidence-trigger-done.md, run on the new text only.
