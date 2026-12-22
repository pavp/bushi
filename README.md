# Bushi

An engineering harness for AI coding agents. Targets Claude Code first, with a runtime adapter model so other agents can be added later.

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

For the Pi coding agent (1.10.0 or later), `bushi install --runtime pi` adds Bushi to Pi's agent directory (`PI_CODING_AGENT_DIR`, else `~/.pi/agent`) as a local package; `doctor` and `uninstall` take the same `--runtime pi`. It also installs the `pi-web-access` package, limited to keyless search with Exa and Parallel. Bushi never installs Pi itself.

In Pi, Bushi checks tool calls before they run, those made from codemode scripts included: the commit, push and discard checks, the plan gate, the protection of Bushi's own state, and your permission rules. Pi asks for nothing before it runs a tool, and neither does Bushi until you choose a permission mode that asks or write an `ask` rule. The rules live in `bushi/permissions.json` in Pi's agent directory, which install writes once with the deny rules Claude Code gets; Claude Code's own settings are neither read nor changed:

```json
{ "permissions": { "deny": ["Bash(npm publish *)", "Read(.env)", "WebFetch(domain:example.com)", "mcp__github"] } }
```

- Rules use [Claude Code's syntax](https://code.claude.com/docs/en/permissions) and tool names. With a path, `Read(...)` covers Pi's read, grep, find and ls, and `Edit(...)` covers edit and write. Without one, a name covers a single tool: `Read`, `Grep`, `Glob` (find), `LS`, `Edit`, `Write` or `Bash`; to make Pi read-only, deny `Edit`, `Write` and `Bash`. `WebSearch` covers web_search and source_check, `WebFetch` covers fetch_content, and MCP tools are `mcp__<server>` or `mcp__<server>__<tool>`. Any tool not named here goes by its Pi name, such as `codemode`. A path that starts with one slash is relative to the agent directory.
- `deny` rules refuse a call in every mode. `ask` rules ask you first, also when an `allow` rule matches; in `dontAsk` they refuse. `allow` rules run a call without asking, in the modes that ask. Shell builtins that set variables (`export`, `declare`, `read` and the like) are asked about unless `allow` has `Bash` as a whole: a rule such as `Bash(export *)` has no effect there.
- `/bushi:permissions` shows the rules and what each does. `/bushi:permissions deny Bash(npm publish *)` adds one, with `ask` and `allow` for the other lists, and `/bushi:permissions remove Bash(npm publish *)` takes it out. Changes hold from the next call on.
- A rule for `rm` also covers `/bin/rm` and `xargs rm`. A `Read` or `Edit` rule also covers the common commands that name the file, such as `cat`, `sed`, `cp` or a redirection.
- Rules stop slips, not a determined program. They do not see inside `sh -c`, scripts or other programs, options before a subcommand (`git -C dir push`), files named by a glob (`cat *.txt`), a full path to the command that reads a file (`/bin/cat file`), `git diff --no-index`, or what a search of a parent directory finds.
- The agent cannot edit that file or Bushi's package with its edit and write tools or with common shell commands. If the file is missing or cannot be read, the deny rules install writes apply, and Pi tells you; if it is there but cannot be read, a new session also asks as in `default` mode.
- If bushi is missing, fails or takes more than 5 seconds, the call runs unchecked, unless the mode asks or you have `ask` rules: then Pi asks you, or refuses it in `dontAsk`. Pi tells you once per session, and `bushi doctor --runtime pi` shows why.

`/bushi:mode` sets what runs without asking in the session, and F8 goes to the next mode. The footer shows any mode but `bypassPermissions`. `/bushi:mode acceptEdits save` also starts new sessions in it, as `permissions.defaultMode` in the same file.

| Mode | What runs without asking |
|---|---|
| `bypassPermissions` (default) | Every call no `deny` or `ask` rule matches |
| `default` | Reading files of the working directory, read-only commands such as `git status`, and what `allow` rules cover |
| `acceptEdits` | The same, and changing files of the working directory, with `mkdir`, `touch`, `rm`, `mv`, `cp` and `sed` too |
| `dontAsk` | The same as `default`; everything else is refused, not asked |

- Files that can run code or change settings, such as those in `.git` or `.npmrc`, are asked about before a change in `default` and `acceptEdits`, unless an `allow` rule covers the command that makes it.
- "Do not ask again in this session" shows the rule it adds. For a call the mode asks about it may cover more than that call, such as `Bash(npm test *)`; for one an `ask` rule matches, only the same command, file, site or tool.
- Without a screen to ask on, as in `pi -p`, what would be asked is refused.
- Both commands and F8 work only in Pi's terminal interface, and no `bushi` command edits the mode or the rules. `bushi uninstall` does delete them, so where the agent runs commands without asking, a `Bash(bushi uninstall *)` rule in `deny` keeps it from doing that. Pi has no plan mode.

When a run completes, Bushi's stop checks send the agent on, at most once per run, for an undeclared high-risk change or a finished group of slices you have not said when to deliver. A plan that waits for your approval, and high-risk commits nobody verified, are told to you once per session: Pi cannot launch Bushi's verifier yet, so verify them from Claude Code or publish them yourself.

Bushi tells you and the agent when the session's context use turns high or critical. It measures it against the size at which Pi compacts for the model in use (`compaction.reserveTokens` and its `modelOverrides`), or against the whole context window when automatic compaction is off. `/bushi:context` shows it at any time, with the branch's task document, its current task and the background commands still running, without a model turn. `/bushi:autocompact 150k` makes Pi compact at that much context used, for the model in use only, `auto` goes back to Pi's own size, and with nothing after it the command shows the current one; it saves the size in Pi's `settings.json` and reloads Pi, asking first when that would stop background commands. Turning automatic compaction on or off stays in Pi's `/settings`. After Pi compacts, the agent gets the task document, its current task and any stop you asked for before it answers again.

In Pi's interactive and RPC modes the agent can run commands in the background: `bash_background` starts one and answers at once, `bash_output` reads its last lines and `kill_shell` stops it with every process it started. When a command ends, the agent gets its exit code, last lines and log path, and takes a turn if it was idle; if it ended before you pressed Escape, the agent reads that with your next message. One the agent stopped is not announced. If another extension already provides one of these tools, Bushi adds none of them. The checks on `bash` and your `Bash` rules cover `bash_background` too, and a commit in the background is refused.

- Up to 25 commands run at once. A command counts as running until the processes it left with `&` end too, so `watcher & npm test` is announced only when the watcher ends.
- A log keeps the first 20 MB of the output, readable only by you. The last lines the agent reads are always the latest.
- Quitting Pi, closing its terminal, changing session or reloading stops every command and removes the logs. A crash or a forced kill of Pi (`kill -9`) does neither: look for what still runs with `ps`.
- Some processes can outlive their command and Pi: those that detach on their own (`disown`, `(command &)`, `setsid`, daemons, an `&` inside a script), those of a command that sets its own `EXIT` trap or ends with `exec` after an `&`, and one started in the instant of the stop.
- With macOS's own bash (3.2), a fatal shell error such as an unset variable under `set -u` can end with exit code 0. Read the last lines before you trust a 0.
- An `EXIT` trap in Pi's `shellCommandPrefix` does not run for these commands.
- In rare cases, stopping a command whose shell has already ended can stop another program that got the same process number.

Rules work on macOS, Linux and WSL. Bushi's agents are not in Pi yet.

`bushi upgrade` replaces bushi with the latest release and converges every install; `bushi upgrade --check` only reports.

To show command output in a pull request as an image, `bushi capture term --out out.png -- <command>` draws it as a terminal card (`--file <saved>` with `--command` or `--title` draws output saved earlier instead), and `bushi capture diff` draws a before and an after with the changed lines marked; both print a JSON line with the files and their alt text. With `--command`, a saved file that already starts with a `$ ` command line is refused, since `--command` draws that line. Each card keeps its alt text in the PNG, and `bushi capture check pr-block.md` reports every image of an evidence block whose alt text is not the one printed. `bushi capture html pr-block.md --out evidence.html` writes the same block as one inert HTML page, images embedded, for a pull request's Artifacts tab; it refuses a block outside the evidence format or a page over 8 MiB.

Run `bushi` with no command in a terminal to open a menu for install, upgrade, uninstall, doctor and the agents' models; every action is also a command (`bushi help`).

## Development

`scripts/test.sh` runs the whole suite like `go test ./...`, with `go vet` first, and splits `internal/agents/claude`, whose tests run one at a time, across parallel processes (`BUSHI_TEST_SHARDS`, default 6). `scripts/test.sh -run REGEX [PACKAGE...]` runs only the matching tests of the named packages, for a quick check while iterating. A whole run skips `internal/agents/claude` when its test binary, its directory, the git version and the shard count match a run that passed on this machine (`--force` runs it anyway); CI always runs it. CI checks `gofmt`, runs `scripts/test.sh` and actionlint on every push to main and every pull request; a release publishes only a commit whose CI run passed; main accepts only commits whose `ready-to-merge` check passed, and that check passes only when every other CI job did.
