# Bushi

An engineering harness for AI coding agents. Works with Claude Code and with OpenCode 2.6 or later.

## Install

With Homebrew:

```sh
brew install pavp/tap/bushi
```

Or with the install script of a release (replace `<tag>` with a release tag, for example `v0.1.0`):

```sh
curl -fsSL https://raw.githubusercontent.com/pavp/bushi/<tag>/install.sh | sh
```

The script installs to `~/.local/bin` (`BUSHI_INSTALL_DIR` changes it), verifies the sha256 checksum, and installs the latest release unless you pass a version (`sh install.sh 0.1.0`), which is also how to go back to an older one. Then set Bushi up in Claude Code:

```sh
bushi install
```

### OpenCode

```sh
bushi install --runtime opencode
```

It needs OpenCode 2.6 or later and adds to its config directory Bushi's instructions for the build and plan agents, the skills, the writer, explorer, verifier and reviewer agents, Context7 and the shell guards: a commit that holds secrets, a command that discards uncommitted work, a force push or a deletion of the default branch, and writes to Bushi's own state, by a command or a file edit, are refused, so is reading, searching or changing a secret file (`.env`, `~/.ssh`, `*.pem`, `*.key`, `secrets/` and the like, but not a template such as `.env.example`) with OpenCode's file tools, and a wider search leaves out what it found in one, so is a shell command that names one to read or write it (`cat .env`) or that deletes the whole home or disk, an edit of a task document reports its errors to the agent, and a commit reports the slice's size against its budget. A session that opens, is resumed or is compacted tells the agent the branch's task document, and the summary keeps the task; you and the agent are told when its context is getting full, and a turn that ends with high-risk work nobody declared, or a finished delivery you were not asked about, is sent back once. A running OpenCode loads it by itself; its agent list then shows "(with Bushi)" beside build and plan. While a plan of two or more slices waits for you, edits, commits and writer launches are refused until you type a reply; when a writer or verifier launch lacks what it needs, or asks for what the agent may not do, the agent is told the fix, and an edit a writer makes outside the paths it was given is refused. Install with `--no-plan-gate` to stop holding work for the plan. A push or a pull request with high-risk commits no verifier passed is reported to the agent, a merge of one is refused, and a turn that ends with one asks for the verifier once. Engram memory works as on Claude Code: the agent sees the project's past decisions when a session starts and saves new ones, and install adds Engram's plugin, or keeps yours; `--no-engram` leaves it out. Your `opencode.json` is not changed.

`--runtime opencode` also points `bushi doctor`, `bushi uninstall` and `bushi config` at OpenCode; without it they act on Claude Code. Each keeps its own agent models: `bushi config set verifier --runtime opencode --model provider/model#variant`. OpenCode's own `general` agent takes a model the same way, unless your OpenCode config already gives it one.

OpenCode shows the agent a message you send while it works once the running command ends. Bushi asks the agent to run commands over 30 seconds in the background, and when one still holds your message it does what Ctrl+B does: the command goes on in the background and the agent reads you at once. A command that makes a commit keeps your message waiting until it ends, since Bushi checks the commit then. To leave a message for when all the work is done, press Ctrl+X and then Enter.

### Secret files

On both runtimes, a shell command that names a secret file (`.env`, `~/.ssh`, `*.pem`, `*.key`, `secrets/` and the like, but not a template such as `.env.example`) to read, load, send or write it is refused, such as `source .env`, `bash -c 'cat .env'` or `curl -d @.env`; one that only hands it to a program, such as `node --env-file=.env`, runs. On Claude Code this adds to its `permissions.deny`, and holds even when you took the file out of that list. A script that opens the file itself and a recursive search such as `grep -r` are not caught. To get a notice instead, or nothing, set `"controls": {"secret-files": "notice"}`, or `"off"`, in Bushi's `config.json`.

### Context counter

The agent and each subagent are told about how many tokens are left before their own context is compacted, out of how many, and that work continues after it, so they can plan long work without cutting it short; you are not shown it. On Claude Code they read the figure after every batch of tool calls, about 35 tokens each time; on OpenCode, each time 5% more of the context is used, about 115 tokens each time.

`BUSHI_CONTEXT_COUNTER=0` turns it off. On Claude Code, put `"env": {"BUSHI_CONTEXT_COUNTER": "0"}` in its `settings.json` and start a new session. On OpenCode, `export BUSHI_CONTEXT_COUNTER=0` in your shell profile, open a new terminal and run `opencode service restart`, which ends the sessions running in it.

### Local files in worktrees

A new git worktree lacks the files git ignores, such as `.env.local`. When a session starts in a linked worktree, on either runtime and whoever made the worktree, and when the agent makes one with `git worktree add` or Claude Code's EnterWorktree, Bushi copies there the `.env*` files that the main checkout has and git ignores; the agent is told their names, never their contents. A `.worktreeinclude` in the main checkout, in `.gitignore` syntax, decides instead when there is one: use it to copy other ignored files, fewer, or none (an empty one). A file is copied only when both checkouts ignore it and it is not there yet, and without a `.worktreeinclude` the directories git ignores whole, such as `node_modules/`, are left out. `bushi install --no-worktree-files` turns the copy off.

`bushi upgrade` replaces bushi with the latest release and converges every install; `bushi upgrade --check` only reports.

To show command output in a pull request as an image, `bushi capture term --out out.png -- <command>` draws it as a terminal card (`--file <saved>` with `--command` or `--title` draws output saved earlier instead), and `bushi capture diff` draws a before and an after, removed lines in red and added ones in green; both print a JSON line with the files and their alt text. A response saved from `curl -i` is drawn as a request panel with `--request "DELETE /projects/42"` instead of `--command`, `--as <role>` for who asked and `--header <name>` for a response header worth showing; passwords, tokens and cookies come out as a blur that holds nothing of them, as does any `‹redacted›` in a saved output. An assistant's saved answer is drawn as a conversation, its Markdown formatted, with `--session "<the request>"`. Rows saved as CSV or tab-separated text, such as a table's columns before and after a migration, are drawn as a table with `--table <name>`, only the rows that differ marked. A program that calls a library is drawn over the result it printed with `--code <program>`. `bushi capture measure --out out.png --title <workload> <before> <after>` draws two sets of runs, one value such as `840 ms` per line, as two bars with their median and range. `bushi capture run --out <saved> -- <command>` saves an output with its colors and exit code for either of them to draw. With `--command`, a saved file that already starts with a `$ ` command line is refused, since `--command` draws that line. `bushi capture web --out out.png --path /settings/team shot.png` puts a web screenshot in a browser frame with its path and size (`--per-row 2` for one of a pair). Each card keeps its alt text in the PNG, and `bushi capture check pr-block.md` reports every image of an evidence block whose alt text is not the one printed. `bushi capture html pr-block.md --out evidence.html` writes the same block as one inert HTML page, images embedded, for a pull request's Artifacts tab; it refuses a block outside the evidence format or a page over 8 MiB.

To review a change, type `/bushi-review` in Claude Code or `@bushi-review` in OpenCode, then the branch, commit or PR to review, or `against main` for your branch: one agent, `bushi-reviewer`, runs in the background with six isolated reviewers that look for security, readability, test, failure, structure and intent problems, and your conversation gets only its report by severity. It edits nothing; the model and effort you pick for `bushi-reviewer` in the menu are the whole review's.

Bushi also starts that review by itself, before the verifier or the pull request, or before it finishes, when a change touches something delicate: secrets or permissions, stored data, concurrency, CI or dependencies, code others use, instructions for agents, or code with no test. It says why it starts, fixes the serious problems it confirms and sums up the rest; ask for the whole report if you want it. Each one costs about $2 with Claude Opus. To turn it off, say "no review" in the conversation or in your project's instructions.

Run `bushi` with no command in a terminal to open a menu for install, upgrade, uninstall, doctor and the agents' models; every action is also a command (`bushi help`).

## Development

`scripts/test.sh` runs the whole suite like `go test ./...`, with `go vet` first. The packages that hold most of the time, `internal/agents/claude`, `cmd/bushi` and `internal/agents/opencode`, run their tests one at a time, so the script gives each test a process of its own, as many at once as the machine has cores (`BUSHI_TEST_JOBS` changes that). It runs only the tests a change can affect: a test of those three packages is skipped when no code it ran, no declaration it mentions and no file it read changed since it passed on this machine, in any worktree, and `go test` skips the other packages whose inputs did not change. It cannot see a change in the environment alone; `scripts/test.sh --all` runs every test. `scripts/test.sh -run REGEX [PACKAGE...]` runs every matching test of the named packages. CI always runs every test. CI checks `gofmt` and actionlint, and runs the whole suite split over parallel jobs with `scripts/test.sh --part I/N`, on every push to main and every pull request; a release publishes only a commit whose CI run passed; main accepts only commits whose `ready-to-merge` check passed, and that check passes only when every other CI job did.
