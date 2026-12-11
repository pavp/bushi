# Media by type of change

Read when choosing what a card shows. Media come from what can be captured today: terminal output through `bushi capture term` and `bushi capture diff`, and web screens through the project's own Playwright per `references/capture-web.md`. A change that is not UI shows the product's own command output, never a test runner's: a red-to-green test run only says that a test changed, not what the user now sees.

## What each type shows

| Type | The card shows | Captured with | Example |
|---|---|---|---|
| CLI | The command the user types and its output, before and after | Both saved outputs through `bushi capture diff`; something new through `bushi capture term` | `### deploy --dry-run lists the files it would upload`, the command's output before and after |
| API | The request as a code block above the media, then the response status line and body, before and after | `curl -sS -i <url>` saved on both sides, drawn with `bushi capture diff` | |
| Hooks | The action the hook guards and what the user sees: the refusal or the allowed result, with its message | The guarded command run on both sides, `bushi capture diff` | `### A commit straight to main is refused`, the refusal stacked, `Input: git commit on the main branch.` |
| Logs | Only the lines the change adds, removes or rewords, from the run that triggers them | The run filtered to those lines with the same filter on both sides, `bushi capture diff` | |
| Infra | The plan, never an apply: the resources it adds, changes or destroys, with account ids redacted | The project's plan command on both sides, `bushi capture diff`, captioned `Conditions: plan only, not applied.` | |
| Release | A clean install of the published build reporting its version | The install command and the version command, `bushi capture term` | |
| Refactor | One representative pair with `Identical output: <n> of <n> commands compared` | The unchanged captures, one pair drawn with `bushi capture diff` | `### bushi doctor prints the same report`, one pair, `Identical output: 14 of 14 commands compared.` |
| Dependency upgrade | The product command the upgraded dependency serves, unchanged, as for a refactor; the version change stays in `evidence.md` | The unchanged captures | |
| Skill or agent text | The lines of one session's answer that show the behavior, verbatim and redacted; before and after when the behavior changed | The walker's answer saved and drawn with `bushi capture term --file <saved> --title <the request>`, or base and branch answers with `bushi capture diff --title <the request>`, captioned `Count: <the behavior> in <n> of <n> fresh sessions that saw only the request.` | `### The assistant asks before deleting files`, the session capture, `Count: it asked first in 2 of 2 fresh sessions that saw only the request.` |
| Web | The same screen at the same size and crop, before and after; a screen that is new shows after alone; with a reference, the reference first | The project's Playwright per `references/capture-web.md` | `### The team list shows each member's role`, the screen side by side, `Input: /settings/team, signed in as an admin.` |
| Job or queue | A message put on the queue with the project's own enqueue command or job runner, then the log lines the change adds or rewords and a read of the record it changes; none in the project → no card | The run's filtered log lines and a read of the resulting state on both sides, `bushi capture diff` | |
| Migration | The schema, or one count query for a data migration, before and after, on a database this run created and removes, never one that existed before; none can be created without asking → no card | The project's schema dump on both sides, `bushi capture diff`, captioned `Conditions: a disposable database.` | |
| Permissions | The same request as the role the rule concerns, before and after, tokens redacted; a rule that splits two roles shows both on the branch, the table header naming each role | `curl -sS -i` per role, `bushi capture diff` | `### A viewer can no longer delete a project`, 200 before and 403 after |
| Library | When a public function reaches the change: a short driver in the evidence folder's `scratch/` calling it, its code as a code block above the media, its output before and after | The driver's output on both sides, `bushi capture diff` | |
| Performance | The same workload measured on both sides, more than once | The measuring command's output on both sides, `bushi capture diff`, captioned `Count: <n> runs per side.` | |
| Internal rule that no request, command or job run reaches | No card | No media | Stays in `evidence.md` |
| Docs | No card | No media | The block holds only `No images or video for this change.` |

- A saved file holds only the output of one request or command on one side: `--command` or `--title` draws the card's first line, so never write the command into the file. Never cut a response out of a larger file: a filter that keeps the status line can drop the body, which follows a blank line in `curl -i` output, on one side only.
- A feature flag: the pair is the flag off and on, the table header naming each side (`| Flag off | Flag on |`).
- Several locales or variants of one screen: three images per row, one per locale, the header naming each.
- Concurrency, retries or anything that varies run to run: a loop in `scratch/` that prints one line per run and the total (`<n> of <n> runs`), drawn with `bushi capture term`, never one capture.
- A CI result is never shown: what CI reports is already on the pull request.

## When media is withheld

| Case | Instead |
|---|---|
| A security fix | No card; its impact in words goes in the PR summary, with no reproduction, payload, request, input or path that triggers it |
| Output with secrets, tokens, cookies or personal data | Redacted to `‹redacted›` before capture; output that cannot be redacted gets no card |
| Non-deterministic output (timestamps, ids, ordering) | Masked to a fixed value on both sides before capture; output that stays unstable gets no card |
| Huge output | Only the lines that prove the criterion, filtered the same way on both sides; when no filter isolates them, no card |
| Characters the card font lacks (CJK, emoji) | The output as a code block, since those characters draw as empty boxes |
