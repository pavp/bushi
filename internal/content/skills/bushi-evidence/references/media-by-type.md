# Media by type of change

Read when choosing what a card shows. Media come from what can be captured today: terminal output through `bushi capture run`, which saves an output with its colors and exit code, and `bushi capture term` and `bushi capture diff`, which draw it, and web screens through the project's own Playwright per `references/capture-web.md`. A change that is not UI shows the product's own command output, never a test runner's: a red-to-green test run only says that a test changed, not what the user now sees. The one exception is a suite the ask delivers, below.

## What each type shows

| Type | The card shows | Captured with | Example |
|---|---|---|---|
| CLI | The command the user types and its output, before and after | Both saved outputs through `bushi capture diff`; something new through `bushi capture term` | `### deploy --dry-run lists the files it would upload`, the command's output before and after |
| API | A request panel: method, path, status and body, before and after; a body the request sends goes as a code block above the media | `bushi capture run --out <saved> -- curl -sS -i <url>` on both sides, drawn with `bushi capture diff --request "<method> <path>"`, something new with `bushi capture term --file <saved> --request "<method> <path>"`; add `--header <name>` for each response header the change affects, no other | `### An unknown project answers 404`, 500 before and 404 after |
| Hooks | The action the hook guards and what the user sees: the refusal or the allowed result, with its message | The guarded command run on both sides, `bushi capture diff` | `### A commit straight to main is refused`, the refusal stacked, `Input: git commit on the main branch.` |
| Logs | Only the lines the change adds, removes or rewords, from the run that triggers them | The run filtered to those lines with the same filter on both sides, `bushi capture diff` | |
| Infra | The plan, never an apply: the resources it adds, changes or destroys, with account ids redacted | The project's plan command on both sides, `bushi capture diff`, captioned `Conditions: plan only, not applied.` | |
| Release | A clean install of the published build reporting its version | The install command and the version command, `bushi capture term` | |
| Refactor | One representative pair with `Identical output: <n> of <n> commands compared` | The unchanged captures, one pair drawn with `bushi capture diff` | `### bushi doctor prints the same report`, one pair, `Identical output: 14 of 14 commands compared.` |
| Dependency upgrade | The product command the upgraded dependency serves, unchanged, as for a refactor; the version change stays in `evidence.md` | The unchanged captures | |
| Skill or agent text | The lines of one session's answer that show the behavior, verbatim and redacted; before and after when the behavior changed | The walker's answer saved and drawn with `bushi capture term --file <saved> --session <the request>`, or base and branch answers with `bushi capture diff --session <the request>`, captioned `Count: <the behavior> in <n> of <n> fresh sessions that saw only the request.` | `### The assistant asks before deleting files`, the session capture, `Count: it asked first in 2 of 2 fresh sessions that saw only the request.` |
| Web | The same screen at the same size and crop in a browser frame, before and after; a screen that is new shows after alone; with a reference, the reference first | The project's Playwright, each screen framed with `bushi capture web`, per `references/capture-web.md` | `### The team list shows each member's role`, the screen side by side, `Input: /settings/team, signed in as an admin.` |
| Job or queue | A message put on the queue with the project's own enqueue command or job runner, then the log lines the change adds or rewords and a read of the record it changes; none in the project → no card | The run's filtered log lines on both sides, `bushi capture diff`; the record read on both sides as for a migration | |
| Migration | The schema, or one count query for a data migration, before and after, on a database this run created and removes, never one that existed before; none can be created without asking → no card | The changed table's columns, or the rows, queried as CSV or tab-separated text with their header (`psql --csv`, `sqlite3 -csv -header`, `mysql --batch`) and saved with `bushi capture run --out <saved>` on both sides, drawn with `bushi capture diff --table <table name>`, captioned `Conditions: a disposable database.` | `### Projects can be archived without deleting them`, the table's columns before and after |
| Permissions | The same request as the role the rule concerns, before and after, tokens redacted; a rule that splits two roles shows both on the branch, the table header naming each role | `curl -sS -i` per role, saved and drawn as for an API with `--as <role>`; two roles on one side take `--as` twice, in the order of the files, and nothing is marked | `### A viewer can no longer delete a project`, 200 before and 403 after |
| Library | When a public function reaches the change: a short driver in the evidence folder's `scratch/` calling it and printing the result, a few lines with nothing the call does not need, and what it printed before and after | The driver run on both sides with `bushi capture run --out <saved>`, drawn with `bushi capture diff --code <driver>`, a new function with `bushi capture term --file <saved> --code <driver>`; no code block above, the image shows it | `### European prices are read correctly`, the call and its result, before and after |
| Performance | The same workload measured on both sides, more than once | The measuring command's output on both sides, `bushi capture diff`, captioned `Count: <n> runs per side.` | |
| Test suite the ask delivers | The suite the ask names, run by the project's own script: each new or repaired spec with its result and the runner's summary line; new specs show after alone, a repaired spec shows the base and the branch | One run per side saved with `bushi capture run`, the runner's own filter (a tag or a spec name) selecting the specs so nothing is cut from a larger file, drawn from that saved output with `bushi capture term --file <saved> --command <command>` or `bushi capture diff --command <command>`, never with `-- <command>`, which runs the suite again; captioned `Conditions: one run, retries off.` | `### The checkout suite covers paying with a saved card`, the run, `Conditions: one run, retries off.` |
| Internal rule that no request, command or job run reaches | No card | No media | Stays in `evidence.md` |
| Docs | No card | No media | The block holds only `No images or video for this change.` |

- The session look is only for a change to the assistant itself: its instructions, a skill, a prompt or a notice it reads. For any other change an assistant saying that it works proves nothing; show the product. Save only the passage of the answer that shows the behavior, its Markdown as the session wrote it, and always give the `Count:` of sessions, since one is only an example.
- A saved file holds only the output of one request or command on one side: `--command` or `--title` draws the card's first line, so never write the command into the file. Never cut a response out of a larger file: a filter that keeps the status line can drop the body, which follows a blank line in `curl -i` output, on one side only.
- Rows: select only the columns and rows that show the change, up to nine columns, in the same order on both sides, and never real people's data. When each row describes a column, head the first one `column` (in SQLite, `select name as "column", type from pragma_table_info('projects')`), so the image counts columns and not rows. An index or a constraint no table lists goes through the schema dump and `bushi capture diff --command`.
- A request panel, a session and a table hide passwords, tokens and cookies by their names, and what stands beside those names; read the image for any other secret, and redact it in the saved file. Every `‹redacted›` is drawn as a blur of fixed text, never of the secret: never blur or cover a secret on an image yourself.
- A feature flag: the pair is the flag off and on, the table header naming each side (`| Flag off | Flag on |`), screens framed with `--per-row 2`.
- Several locales or variants of one screen: three images per row, one per locale, the header naming each, screens framed with `--per-row 3`.
- Concurrency, retries or anything that varies run to run: a loop in `scratch/` that prints one line per run and the total (`<n> of <n> runs`), drawn with `bushi capture term`, never one capture.
- A CI result is never shown: what CI reports is already on the pull request. New specs that CI already runs on this pull request get no card; a repaired spec keeps its pair.

## A suite the ask delivers

- Only when the criterion is the suite itself. A test that comes with a behavior change stays in `evidence.md`, and the card shows the product.
- Run the suite the ask names; the whole suite only when the ask is the whole suite or the change touches what specs share (fixtures, sign-in, configuration).
- Before any card, each new spec must fail for its own reason on a scratch copy outside the repository with the covered behavior broken. The break and the failure stay in `evidence.md`, never as Before. A spec that still passes leaves the criterion not observed.
- Run it once, with the runner's retries off. A failed run is stated in the card and goes back to whoever builds; never re-run until it passes.
- Here the suite's output is the product's output, so spec titles and paths may appear inside the image. The card title stays plain words.
- Run it through the project's own e2e script without asking, even when it seeds, when that script starts the app it tests; one that targets an app it did not start (a shared or remote URL or database) → ask first. A suite that needs an account, token or seeded data nobody provided gets no card. Records it creates go under State left behind.
- Terminal output only: no HTML report, trace or video, which carry cookies, storage and payloads that cannot be redacted.

## When media is withheld

| Case | Instead |
|---|---|
| A security fix | No card; its impact in words goes in the PR summary, with no reproduction, payload, request, input or path that triggers it |
| Output with secrets, tokens, cookies or personal data | Redacted to `‹redacted›` before capture; output that cannot be redacted gets no card |
| Non-deterministic output (timestamps, ids, ordering) | Masked to a fixed value on both sides before capture; output that stays unstable gets no card |
| Huge output | Only the lines that prove the criterion, filtered the same way on both sides; when no filter isolates them, no card |
| Characters the card font lacks (CJK, emoji) | The output as a code block, since those characters draw as empty boxes |
