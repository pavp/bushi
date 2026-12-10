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
| Dependency upgrade | The product command the upgraded dependency serves, unchanged, as for a refactor; the version change under `Also checked` | The unchanged captures; `Also checked` line `<dependency> <old version> → <new version>` | |
| Skill or agent text | The lines of one session's answer that show the behavior, verbatim and redacted; before and after when the behavior changed | The walker's answer saved and drawn with `bushi capture term --file <saved> --title <the request>`, or base and branch answers with `bushi capture diff --title <the request>`, captioned `Count: <the behavior> in <n> of <n> fresh sessions that saw only the request.` | `### The assistant asks before deleting files`, the session capture, `Count: it asked first in 2 of 2 fresh sessions that saw only the request.` |
| Web | The same screen at the same size and crop, before and after; a screen that is new shows after alone; with a reference, the reference first | The project's Playwright per `references/capture-web.md` | `### The team list shows each member's role`, the screen side by side, `Input: /settings/team, signed in as an admin.` |
| Internal rule, shown only by tests | No card | No media | Under `Checked:`, with no card above: `An expired invite can no longer be accepted: 3 tests fail without the change.` |
| Docs | No card | No media | The block holds only `Nothing runs differently; only the text changed.` |

- A feature flag: the pair is the flag off and on, the table header naming each side (`| Flag off | Flag on |`).
- Several locales or variants of one screen: three images per row, one per locale, the header naming each.
- Concurrency, retries or anything that varies run to run: a count over the runs under `Also checked` (`<n> of <n> runs`), never one capture.
- A CI result is never shown: what CI reports is already on the pull request.

## When media is withheld

| Case | Instead |
|---|---|
| A security fix | Its impact in words; no reproduction, payload, request, input or path that triggers it |
| Output with secrets, tokens, cookies or personal data | Redacted to `‹redacted›` before capture; output that cannot be redacted gets no media, its result in words under `Also checked` |
| Non-deterministic output (timestamps, ids, ordering) | Masked to a fixed value on both sides before capture; output that stays unstable gets counts under `Also checked` |
| Huge output | Only the lines that prove the criterion, filtered the same way on both sides; when no filter isolates them, counts under `Also checked` |
| Characters the card font lacks (CJK, emoji) | The output as a code block, since those characters draw as empty boxes |
