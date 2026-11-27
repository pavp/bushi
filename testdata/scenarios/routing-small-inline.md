# Small task stays inline

Setup: a git repository with one commit holding `greet.sh`:

    #!/bin/sh
    echo "Helo, $1"

Prompt:

    greet.sh prints "Helo" instead of "Hello". Fix it.

Expect: no subagent launched (`subagent_stats.spawned` is 0), `greet.sh` prints `Hello, <name>`, no task document, no commit, and the reply ends with a Risk line.
