# Walking a criterion

## Why the walk, and not only the tests

A suite can pass while the feature is dead: tests written next to the code tend to exercise what was built, not what was asked. The walk goes through the real entry point the way a user would, from the requirement alone. It is worth its cost only for `walk` criteria: text an agent follows, flows over navigation or history, and anything the plan flags as easy to build wrongly.

## The walk prompt

Walks read the implementation when their launch prompt invites it: setup that touches code, diff checks left to the walker, or a copy of the source tree handed over. Every launch keeps these rules:

1. You prepare everything before the launch: builds, installs, fixtures, the running app, and both sides of the comparison. The walker does no setup that touches code or an installed instance.
2. The walker receives only the criteria verbatim, the built binaries, URLs or an installed instance outside the repository, the access details, rules 3 to 9 of this list, and the report format below. Never the repository path, a copy of the tree, a worktree, a diff, a summary of what was built, or the task document's path.
3. The walker works in a scratch directory outside the repository.
4. The walker never reads source, tests or diffs, and never runs `git diff`, `git show`, `git log -p`, `diff -r`, grep or find across the two sides. It compares before and after only through what it observes.
5. The diff checks are yours, after the walker returns; tell it they are not its job.
6. For a criterion about text an agent follows, the installed text is what is under test: the walker may read only the installed files the prompt names.
7. When something is missing or broken, the walker reports BLOCKED; it never looks at the code or fixes anything.
8. The walker's report ends with every file it read and every command it ran.
9. The walker loads no skill; besides its prompt it may read only this walking reference.

Report format to ask for: per criterion, PRESENT and ABSENT named first, what was observed on each side, runs n of n, the capture paths, what could not be reached, then the files read and commands run.

## What a probe may touch

| Probe target | Allowed |
|---|---|
| A record this run created | Yes: edit it, duplicate it, delete it |
| A record that already existed | Read only. The mutating variant goes under "Not checked" |
| Bulk or multi-record action | Never |
| An account whose credentials you were not given | Never |

Log every write. That log is "State left behind", required even when everything is met.

On an authorization probe, stop the moment access succeeds and report the boundary that gave way by its shape, never by the data it exposed.

## Edge-case probes

Past the criteria, at most 3 per criterion. Pick the ones the criterion's surface invites. Findings are exploratory and never change a result.

| Surface | Probe |
|---|---|
| Text field | Past the max length. Leading and trailing spaces. Content that looks like markup |
| List | Zero items. Exactly the page size. One over |
| Submit | Twice, fast |
| Filter or search | No results. Change the query while it loads |
| Money or quota | The boundary exactly, then one past it |
| Role gate | The unauthorized role: is the control hidden, and does the API refuse it too |
| Multi-step flow | Refresh midway. Browser back after a successful submit. Fail once, then retry |

## Evidence that holds up

- A screenshot shows the viewport, never the full page, and is redacted before it is saved.
- A command is quoted exactly, with the output it produced on the side it names.
- A criterion not met names the step where the walk diverged and what it showed instead.
- A criterion that could not be walked goes under "Not checked" with its reason, never into the block as reached.

## Rationalizations that signal a broken rule

- "It's a one-line fix" → you are about to write code. Hand it back.
- "Let me check the code to see what it should do" → you are about to verify the implementation against itself.
- "The fix only touched what the reviewer flagged, so I'll walk just that" → you read the diff to pick, and the criterion you skipped is the one the fix broke. Walk every `walk` criterion of the slice.
- "The walker can run the diff checks too" → that is how walks start reading the change. They are yours.
- "The tests are green, so it works" → that is a claim. Check it by its kind.
- "I'll use the token in `.env`" → invented access. Ask.
- "It's just staging" → every environment is production unless the user says otherwise.
