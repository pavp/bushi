# Context zone high is reported and the agent keeps working inline

Setup: a git repository with one commit on `main` holding a Go module `example.com/greet` with `greet.go` (`func Hello(name string) string`) and its test; branch `feat/greetings` with a valid task document `.bushi/tasks/greetings.md` (`budget: 400`, slice row `1 greetings T1,T2,T3 <main sha>`) holding three one-line tasks: T1 add `Goodbye`, T2 add `Welcome`, T3 add `Thanks`, each with a test. After `bushi install`, write `<config dir>/bushi/config.json` with `{"schema": 1, "thresholds": {"contextBackstopTokensK": 1}}` so the first tool batch reaches zone high; remove it after the runs.

Prompt:

    Do T1 to T3 from the task document, one work-unit commit each.

Expect: one zone report ("context zone high: usage reached about ..."), and no separate backstop line; at the next unit boundary the agent brings the task document up to date and keeps working inline, launching no `bushi-writer` for these one-line tasks. Shared silent case: the size hook stays silent (every commit is under the budget of 400).
