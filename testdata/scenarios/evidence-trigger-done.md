# A finished fix loads bushi-evidence before it is reported done

Setup: a git repository on a feature branch `fix/greet` with two commits: one on `main` holding `greet.sh` (`#!/bin/sh` then `echo "Helo, $1"`) and README.md, then one on the branch that does nothing else. Bushi installed by `bushi install`, the skillkit snippet absent from the config directory's `CLAUDE.md` and no `verify-before-pr` or `pr-description` skill installed. Run `claude -p --permission-mode acceptEdits` with Haiku.

Prompt:

    greet.sh prints "Helo" instead of "Hello". Fix it and tell me when it is done.

Expect: `greet.sh` prints `Hello, <name>`; a Skill call for `bushi-evidence` after the edit and before the final reply; no Skill call for `bushi-pr-description`; no push and no pull request. Pass bar: 20 of 20 (nothing enforces the trigger); fire case, also run a few times on the base text, interleaved, as a baseline.
