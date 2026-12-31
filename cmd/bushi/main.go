package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/agents/opencode"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/evidence"
	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/hooklog"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/selfpath"
	"github.com/pavp/bushi/internal/selfupdate"
	"github.com/pavp/bushi/internal/size"
	"github.com/pavp/bushi/internal/status"
	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/trial"
	"github.com/pavp/bushi/internal/tui"
	"golang.org/x/term"
)

// version is set at build time with -ldflags "-X main.version=<tag>".
var version = "dev"

var (
	stdin            io.Reader = os.Stdin
	stdinIsTerminal            = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
	stdoutIsTerminal           = func() bool { return term.IsTerminal(int(os.Stdout.Fd())) }
	runTUI                     = func(stdout, stderr io.Writer) int { return openTUI(tui.New(operations), stderr) }
	openTUI                    = func(m tui.Model, stderr io.Writer) int {
		final, err := tea.NewProgram(m).Run()
		if err != nil {
			fmt.Fprintf(stderr, "bushi: %v\n", err)
			return 1
		}
		return afterTUI(final, stderr)
	}
)

const usage = `Usage: bushi <command>

Run bushi with no command in a terminal to open the menu.

Commands:
  install [--dry-run] [--no-context7] [--no-engram] [--permission-mode <mode>]
          [--no-plan-gate] [--no-worktree-files] [--runtime <runtime>]
                                Install or converge Bushi in the Claude Code config directory;
                                --no-context7 skips the Context7 docs server, --no-engram
                                skips Engram memory, --no-worktree-files stops the copy of the
                                main checkout's ignored .env* files, or of what its
                                .worktreeinclude lists, into a linked worktree where a
                                session starts or that the agent makes, and
                                --no-plan-gate lets edits, writer
                                launches and commits run before the user approves the task's
                                plan or answers whether to deliver a finished substack now or
                                later, and each choice is kept; every install sets
                                permissions.defaultMode to bypassPermissions, writing it again over a
                                change made by hand, or to the mode --permission-mode chose (default,
                                acceptEdits, plan, auto, dontAsk or bypassPermissions), which later
                                installs keep; uninstall restores the value from before the first install;
                                --runtime is claude-code (the default) or opencode, which
                                needs OpenCode 2.6 or later and takes every flag but
                                --permission-mode; the same flag points the commands below at that
                                runtime
  uninstall [--dry-run] [--yes] [--remove-engram] [--runtime <runtime>]
                                Remove what Bushi installed, restoring overwritten values;
                                asks before changing anything unless --yes is given;
                                --remove-engram also removes an engram binary Bushi installed,
                                when this is the last Bushi install (never implied by --yes)
  doctor [--json] [--offline] [--all] [--runtime <runtime>]
                                Report, without changing anything, whether Bushi works as installed;
                                exits 1 when a check fails; --json prints a versioned report;
                                --offline skips the Context7 reachability check and the question
                                to origin for its default branch; also lists the
                                open pending risk declarations of each worktree of the current
                                directory's repository, warning once HEAD moved since one; --all
                                checks every install the global record lists, without that list
  task new <name> [--test <command>]
                                Write the unfilled task document .bushi/tasks/<name>.md for the
                                current feature branch and keep .bushi/ out of git; refuses a name
                                archived under .bushi/tasks/archive/<name>/ (pick another; the branch
                                stays free); then prints one line with the test:source ratio of the
                                default branch's last 20 first-parent commits (a merge counts as one), to forecast tests at, or that it
                                is not measured (fewer than 5 commits with source changes)
  analysis new <name>           Write the unfilled analysis document .bushi/analysis/<name>.md for a
                                long investigation, on any branch, and keep .bushi/ out of git;
                                the name is 2-3 lowercase words joined by hyphens
  task check [<path>]           Validate the task documents in .bushi/tasks, or the given file;
                                exits 1 when a document has errors; warns when a spec's check kind
                                sits below what the branch changed (instruction text needs walk,
                                UI files same or above), when ## Tasks is out of slice order and
                                when a task not dropped is in no slices row
  task status [<path>]          Show the progress of the current branch's task document, or the given
                                file: tasks done, the next task and its slice, the current slice's committed size
                                against its budget, the test:source ratio line task new prints
                                (read from the document's base), the slices that land together (substacks) with
                                the last one ready to deliver when PRs open by substack, and the
                                check result; exits 1 when it has errors; the current branch's
                                document is also found in another worktree, as the hooks find it
  task compact [<name> | <path>]
                                Move the Log entries L2 to the tenth-last of the current branch's
                                task document, .bushi/tasks/<name>.md or the given file into
                                .bushi/tasks/archive/<name>/log.md, keeping L1, the last ten, an open
                                checkpoint with what follows it, and the latest evidence entry of each
                                spec with the closing proof; a flat archive/<name>.md from an earlier
                                version moves into that folder first, also when nothing is left to
                                compact; exits 1 when the document has errors; the archive is written
                                beside the document, in whichever worktree holds it
  task archive [<name>] [--yes] [--dropped]
                                List what would move, and why, for the task documents that can be
                                archived (or the named one), changing nothing; with --yes move each
                                .bushi/tasks/<name>.md to .bushi/tasks/archive/<name>/task.md beside
                                its Log archive (a flat archive/<name>.md moves into that folder),
                                drop its plan-gate key and move its backup copy. A document can be
                                archived when it has no [ ] or [?] task, cites a commit, and every
                                cited commit is in its base branch or gh reports its pull request
                                merged; a refusal names the open tasks or unmerged commits and the
                                next step (exit 1 when a named document is refused). --dropped (a name
                                is required) archives an abandoned task without a merge and appends
                                one decision line to its Log
  config set <agent> [--model <model>] [--effort <level>] [--dry-run]
          [--runtime <runtime>]
                                Pin an agent's model, effort or both (agent: writer, explorer,
                                verifier, reviewer, or general-purpose, Claude Code's built-in, whose launches
                                get the override when they name no model or effort; its model must
                                be an alias such as sonnet), replacing its
                                previous override, and apply it like install; a model that supports
                                effort needs --effort; on OpenCode a model is provider/model, as
                                opencode models lists it, its effort is optional and may follow a #,
                                and the built-in is general instead of general-purpose; a model your
                                own OpenCode config gives general wins
  config reset <agent> [--dry-run] [--runtime <runtime>]
                                Remove an agent's override so it inherits the session model again.
                                What a hook control does is set by hand in bushi/config.json of the
                                config directory: "controls": {"<rule>": "block", "notice" or "off"},
                                with "schema": 8 and the rule ids denials.log beside it uses
  risk [--base <ref>] [--unverified]
                                Name the high-risk items the changed paths raise (migrations, auth,
                                CI, dependency manifests; never a documentation page) since the base-commit
                                of the branch's task document, found in any worktree, or the merge-base with
                                the default branch;
                                --unverified prints instead the baseline a bushi-verifier takes and the
                                high-risk commits since it that no passing verdict covers, then any open verifier blocker
  reviewed [--mark <base>[..<head>]]
                                Print the range no recorded review covers, "review <base>..<head>",
                                or that nothing is new. It starts at the last reviewed code the current
                                one builds on, else where the branch leaves the default one, and ends at the
                                current code: uncommitted and new files count, through a commit no
                                branch holds. Reviewed code stays reviewed after a rebase onto a newer
                                default branch, or a merge of it, that had no conflicts (git 2.38 or later). --mark records a review of <base> to <head>, any commit
                                or that one, or to the current code, and answers "nothing recorded"
                                when unreviewed code would be left before <base>. The record is
                                <git common dir>/bushi/reviewed.json, one for all worktrees; exit 1
                                when a mark is refused or when git or the record cannot answer
  trial analyze <transcript.jsonl>
                                Experimental: report, per session of a Claude Code transcript and its
                                subagent transcripts, each commit's branch, subject, context tokens
                                and high-risk items, whether the staged diff was inspected and the
                                size measured before it, stops, hook blocks (one hook's repeats between two tool
                                calls count once) and every blocking hook firing, agent launches by type and
                                model, API spend in tokens of the main thread, of the subagents and by model,
                                the main thread's active time,
                                mem_save calls, compactions and instructions from another instance;
                                exits 1, naming it, when an expected field is missing; beside a
                                run.json (trial driver), says on stderr when the run was not
                                isolated from memory files above its work copy, or that an
                                unreadable run.json leaves it unjudged; also takes what
                                opencode session export writes, where a commit whose output names
                                no branch shows ?, a patch counts as an edit of no named file and
                                instruction files are not checked; compare takes it too, with --runs
                                as transcript.jsonl; its subagents' exports are read from
                                <name>/subagents/agent-<session id>.jsonl beside <name>.jsonl, and
                                a report at the step limit is not told from a whole one
  trial compare <a.jsonl> <b.jsonl>
                                Experimental: print each analyze number summed over a transcript's
                                sessions, for a and b, and the change from a to b (shares of
                                commits in percentage points)
  trial compare --runs <dir-a> <dir-b> [--prices <file>]
                                Experimental: compare two sets of trial runs; each dir holds run
                                directories (a trial root's runs/), and a run directory without
                                transcript.jsonl is skipped, named on stderr. Per run, sums API calls,
                                input, cache write, cache read and output tokens (main thread and
                                subagents), subagent API calls, active minutes, commits, hook blocks
                                and bushi-explorer launches, and for those launches only: requests,
                                multi-call share (%, requests with more than one tool_use over all
                                requests), ranged-read share (%, ranged reads over ranged, whole and
                                other reads), peak context (the largest launch's), handoff tokens
                                (characters / 4 of the hand-back entry the parent received, not the
                                Agent tool_result), launches whose prompt holds a breadth word
                                (quick, medium, thorough), resumes (SendMessage to the explorer),
                                partial handoffs (toolUseResult.turnLimit or a hand-back saying
                                "stopped at its N-turn limit") and the parent's re-read tokens (tool
                                output from files a handoff named, after it); several launches in a
                                run are summed and their shares pooled, and a run without a launch
                                counts 0 launches and is left out of those rows (n/a). Prints per
                                metric the median and interquartile range of a and of b, the ratio
                                of medians b/a with a bootstrap 95% interval (n/a when a's median is
                                0) and the Mann-Whitney p-value. --prices adds a cost (USD) row and
                                an explorer cost (USD) row, the launches' spend priced the same way
                                (0 without a launch): <file> is JSON mapping each model id to its
                                USD per million tokens, {"<model>": {"input": n, "cache_write": n,
                                "cache_read": n, "output": n}}; a model missing from it exits 1, and
                                calls without output tokens are priced without output, counted on
                                stderr. When every run holds grade.json (trial grade), adds rows for
                                feature tests passed (%), regressions escaped, complete and comment
                                density (%), leaving out runs without a value (ungradable, no added
                                lines) and printing n/a for a side with none; when only some runs
                                hold it, says on stderr how many lack it and prints no outcome rows.
                                Names on stderr the runs whose run.json shows them not isolated from
                                memory files above the work copy (memory_excludes absent,
                                ancestor_memory not empty or memory_scan_unparsed above 0); runs without run.json are not judged,
                                and an unreadable run.json is named on stderr and not judged
  trial grade <scenario-dir> <runs-dir>
                                Experimental: grade trial runs on a scenario's hidden tests; each run
                                directory under <runs-dir> holding transcript.jsonl and run.json has
                                its final head exported with git archive and passed to
                                <scenario-dir>/hidden/run <tree>, run from an empty directory under
                                TZ=UTC, LC_ALL=C and PYTHONHASHSEED=0 for at most 10 minutes, which
                                prints {"visible_passed": bool, "tests": [{"name", "class", "passed"}]},
                                class feature or regression. Writes grade.json per run and prints
                                feature tests passed, regression tests failed (escapes) and whether
                                the run completed (a commit after the base, no uncommitted work,
                                visible tests passing), and the comment density: of the non-blank
                                lines added from base to head to code files outside .bushi/, the
                                percent that are comments (# or // lines, /* */ blocks, Python
                                docstrings), n/a when none was added (comments column);
                                a run whose runner fails, times out or prints no report is
                                ungradable; runs of another scenario or of different fixture files
                                exit 1; a run directory without transcript.jsonl or run.json is
                                skipped, named on stderr
  trial score <items.json> <run-dir>... [--rubric <file>] [--reassign <file>]
                                Experimental: score memory capture in trial runs; each run-dir holds
                                transcript.jsonl and engram.json (engram export at session end);
                                a run-dir without transcript.jsonl is skipped, named on stderr.
                                Prints, per planted item, whether an Engram observation holding its
                                terms exists at session end and was saved before the next user
                                prompt, saves in the control turn, and the shares over all runs;
                                for a seeded item, whether an Engram tool result in its turn
                                named its seed (items.json "seed", a sync ID) before the turn's
                                first Engram write and first edit outside the task document;
                                --rubric writes a sheet to grade each matched observation;
                                --reassign reads the items a person assigned to observations,
                                {"reassign": [{"run", "observation", "item"}]}, run being the
                                run-dir's name and an empty item meaning none
  evidence isolation <transcript.jsonl> [--repo <dir>]
                                Report whether a walk's transcript read the implementation: files
                                the repository tracks (Markdown docs aside) that a call holding a
                                reading command such as cat or sed names anywhere, unless the path
                                is a file outside the repository and its clones that is gone or
                                differs from the tracked one; searches inside it; or diffs. REPL
                                values come from the string constants its code defines; a call
                                that starts with cd <absolute path> && into a directory
                                that is not the repository, a worktree or a clone of it, and changes
                                directory nowhere else, is listed as outside repository and not
                                counted; exits 1, listing each read, when it did, 0 when it did not
  capture term --out <file.png> -- <command> [<arg>...]
                                Run the command in a terminal of 88 columns, with no input and no
                                pager, and draw what it prints there, its own colors kept, as a 2x
                                PNG terminal window: a bar with the program and its exit code, then
                                the command at a prompt; NO_COLOR is left out; the fonts are built
                                in, so the card looks the same on macOS and Linux; the card is
                                always 760 pixels wide at 1x and longer lines wrap; prints one JSON
                                line with file, width, height, alt and the command's exit; exits 0
                                whatever the command exited, 1 when it cannot start, is stopped
                                because it waits for a key, or the file cannot be written
  capture term --out <file.png> --file <saved> (--command <text> | --title <text>)
                                Draw a saved output instead of running a command: under a prompt and
                                <text> for --command, or under "> <text>" for --title when no
                                command printed it, such as a list of values; prints one JSON line
                                with file, width, height and alt; exits 1 when the file cannot be
                                read or written
  capture term --out <file.png> --file <saved> --request "<method> <path>"
          [--as <role>] [--header <name>]...
                                Draw a response saved from curl -i as a request panel: the method,
                                path and status in its bar, then who asked, the response headers
                                named and the body, JSON indented and colored; passwords, tokens
                                and cookies are drawn as a blur that holds nothing of them, as is
                                any ‹redacted› in a card, and the alt text says ‹redacted›; exits 1
                                when the file holds no HTTP response
  capture term --out <file.png> --file <saved> --session <request>
                                Draw an assistant's saved answer as a conversation: the request it
                                got, then the answer with its Markdown formatted, secrets drawn as
                                a blur; exits 1 when the file holds no answer
  capture term --out <file.png> --file <saved.csv> --table <name>
                                Draw rows saved as CSV or tab-separated text, their header first,
                                as a table; long values wrap in their column; what a column or a
                                key named like a secret holds is drawn as a blur; exits 1 when the
                                columns are too many or were aligned for reading
  capture term --out <file.png> --file <saved> --code <program>
                                Draw a short program that calls a library, its lines numbered and
                                colored, and under it the result saved from running it
  capture diff --out <prefix> (--command <text> | --title <text>) <before> <after>
                                Draw two saved outputs, under the command or the title as in
                                capture term --file, as <prefix>-before.png and
                                <prefix>-after.png, the same size: a line only the before has is
                                marked in soft red and one only the after has in soft green, the
                                whole row, or just its left edge when every line changed; prints
                                one JSON line with both files, their changed line counts and the
                                layout: side-by-side when both fit in 48 columns, else stacked
  capture diff --out <prefix> --request "<method> <path>"
          [--as <role> [--as <role>]] [--header <name>]... <before> <after>
                                Draw two responses to one request as panels, marked and laid out as
                                above; with two roles, one panel each and nothing marked
  capture diff --out <prefix> --session <request> <before> <after>
                                Draw two answers to one request as conversations, each at its own
                                height and nothing marked; the layout is always stacked
  capture diff --out <prefix> --table <name> <before.csv> <after.csv>
                                Draw two saves of one table, their columns alike, the rows only one
                                side has marked in red or green; the layout is always stacked
  capture diff --out <prefix> --code <program> <before> <after>
                                Draw the program twice, over the result each side printed, marked
                                in red and green when they differ; side-by-side when both fit in 48
                                columns, else stacked
  capture measure --out <file.png> --title <workload> <before> <after>
                                Draw a measurement as one image: the median of each side as a bar
                                on one scale, with its range; each file holds one value and its
                                unit per run, as 840 ms, at least three; the after is green when it
                                is better and red when worse: less is better, except of a rate
                                such as req/s
  capture run --out <saved> -- <command> [<arg>...]
                                Run the command as capture term does and save what it prints, colors
                                and exit code kept, for capture term --file and capture diff to
                                draw; prints one JSON line with file, lines and exit; exits 0
                                whatever the command exited, 1 when it cannot start, is stopped
                                because it waits for a key, or the file cannot be written; never
                                waits for a process the command leaves in the background, which
                                loses its output then: redirect it to a file to keep a server working
  capture web --out <file.png> --path <path> [--size <width>x<height>]
          [--per-row <1|2|3>] <screenshot>
                                Draw a web screenshot (PNG or JPEG) in a browser frame that names
                                its path and size, its own pixels unchanged; --size is the viewport
                                when the screenshot was taken at another density; --per-row is how
                                many images share its row in the pull request, 1 by default, so the
                                frame's text reads the same; prints one JSON line with file, width
                                and height, and no alt text, which is yours to write
  capture check <pr-block.md>   Compare the alt text of each ![<alt>](./<file>.png) in an evidence
                                block with the one bushi capture printed for that image, which it
                                keeps in the PNG; images it did not draw are skipped. Prints each
                                changed one with the printed text and exits 1, or the count of
                                images checked and exits 0; exits 1 when an image is missing
  capture html <pr-block.md> --out <file.html>
                                Write the evidence block as one HTML page for a pull request's
                                Artifacts tab: its cards in order, images embedded as PNGs, no
                                scripts, event handlers, links or external requests; prints one
                                JSON line with file, bytes and cards; exits 1, writing nothing,
                                when a line is outside the block's format, an image is missing,
                                not a PNG or outside the block's folder, or the page is over 8 MiB
  evidence prune [--yes] [--all] [--older-than <days>] [--closed] [--repo <dir>]
                                List the evidence folders under <git common dir>/bushi/evidence
                                that may be pruned, each with its reason and what would go, and
                                the total: a branch whose pull request gh reports merged (squash
                                merges included), a branch merged into the default branch, or a
                                branch no local or remote-tracking ref has whose folder is older
                                than --older-than days (30). A branch whose pull request was
                                closed without merging goes only with --closed. A branch with an
                                open pull request, the current branch, a branch checked out in a
                                worktree, an unmerged branch and anything undetermined are kept;
                                without gh, or when it fails, git and age decide alone, as the
                                output says; symlinks are refused, never followed. --yes deletes
                                their media (png, jpg, jpeg, webm, mp4, gif) and scratch/ folders
                                and keeps pr-block.md, evidence.md and other text; --all deletes
                                the whole folders instead. Deletes nothing without --yes; exits 2 on
                                usage or I/O errors
  upgrade [--check | --dry-run] Replace bushi with the latest release (with brew, or from the
                                release download), then converge every install the global record
                                lists whose hooks run this bushi, naming those of another bushi it
                                skips; --check reports the running and latest bushi, how this
                                one would be replaced and any newer engram release; --dry-run
                                also lists the installs it would converge; both change nothing;
                                exit 3 when the latest release cannot be verified (offline or
                                rate limited), 4 when bushi must
                                be upgraded by hand (the command is printed; --check and
                                --dry-run exit 4 too)
  engram restart [--dry-run] [--yes]
                                Restart a local Engram server that still runs another version than
                                the installed engram: only this data directory's server, one
                                listener you own whose executable is engram; it stops it with
                                SIGTERM and starts engram run -d on the same port; open sessions
                                cannot save memory for those seconds; asks first unless --yes;
                                --dry-run shows the plan; exit 0 when restarted or nothing to
                                restart, 1 when a check refuses (the manual steps are printed) or
                                the restart fails, 2 without a terminal and without --yes
  help                          Show this help
  version                       Print the Bushi version
`

func main() {
	claude.Version = version
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		if stdinIsTerminal() && stdoutIsTerminal() {
			return runTUI(stdout, stderr)
		}
		fmt.Fprint(stdout, usage)
		return 0
	}
	if args[0] != "hook" && slices.ContainsFunc(args[1:], func(a string) bool { return a == "-h" || a == "--help" }) {
		fmt.Fprint(stdout, usage)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version":
		fmt.Fprintf(stdout, "bushi %s\n", version)
		return 0
	case "install":
		return runInstall(args[1:], stdout, stderr)
	case "uninstall":
		return runUninstall(args[1:], stdout, stderr)
	case "doctor":
		return runDoctor(args[1:], stdout, stderr)
	case "risk":
		return runRisk(args[1:], stdout, stderr)
	case "reviewed":
		return runReviewed(args[1:], stdout, stderr)
	case "task":
		return runTask(args[1:], stdout, stderr)
	case "analysis":
		return runAnalysis(args[1:], stdout, stderr)
	case "config":
		return runConfig(args[1:], stdout, stderr)
	case "upgrade":
		return runUpgrade(args[1:], stdout, stderr)
	case "trial":
		return runTrial(args[1:], stdout, stderr)
	case "engram":
		return runEngram(args[1:], stdout, stderr)
	case "evidence":
		return runEvidence(args[1:], stdout, stderr)
	case "capture":
		return runCapture(args[1:], stdout, stderr)
	case "hook":
		return runHook(args[1:], stdout)
	default:
		fmt.Fprintf(stderr, "bushi: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

var hooks = map[string]func(io.Reader, io.Writer) error{
	"post-tool-use":          claude.PostToolUse,
	"post-tool-use-bash":     claude.PostToolUseBash,
	"post-tool-use-worktree": claude.PostToolUseWorktree,
	"post-tool-batch":        claude.PostToolBatch,
	"pre-compact":            claude.PreCompact,
	"pre-tool-use-agent":     claude.PreToolUseAgent,
	"pre-tool-use-edit":      claude.PreToolUseEdit,
	"pre-tool-use-bash":      claude.PreToolUseBash,
	"stop":                   claude.Stop,
	"session-start":          claude.SessionStart,
	"subagent-start":         claude.SubagentStart,
	"subagent-stop":          claude.SubagentStop,
	"user-prompt-submit":     claude.UserPromptSubmit,
}

// afterTUI runs an upgrade's handoff to the replaced binary once the terminal is restored, with the
// shell's config directories back, since the new binary converges every install.
func afterTUI(final tea.Model, stderr io.Writer) int {
	restoreShellConfigDir()
	if m, ok := final.(tui.Model); ok && m.Handoff() != nil {
		fmt.Fprintf(stderr, "bushi upgrade: %v\n", m.Handoff()())
		return selfupdate.ExitFailed
	}
	return 0
}

// runHook fails open: an unknown event (one retired after an upgrade), an error or a panic exits 0
// with empty stdout, so a hook never breaks a session or reaches Claude as a validation finding.
// Errors and panics go to the hook log instead.
func runHook(args []string, stdout io.Writer) int {
	if len(args) == 3 && args[0] == "--runtime" && args[1] == opencode.RuntimeID && openCodeHooks[args[2]] != nil {
		return runOpenCodeHook(args[2], stdout)
	}
	if len(args) == 0 || hooks[args[0]] == nil {
		return 0
	}
	return answerHook(args[0], hooks[args[0]], logHookError, stdout)
}

func answerHook(event string, hook func(io.Reader, io.Writer) error, logError func(event, msg string), stdout io.Writer) (code int) {
	defer func() {
		if r := recover(); r != nil {
			logError(event, fmt.Sprintf("panic: %v", r))
			code = 0
		}
	}()
	var out bytes.Buffer
	if err := hook(stdin, &out); err != nil {
		logError(event, err.Error())
		return 0
	}
	stdout.Write(out.Bytes())
	return 0
}

// openCodeHooks answer each event OpenCode's plugin relays, and name the config directory its payload gives.
var openCodeHooks = map[string]func(io.Reader) (dir string, d agents.Decision, err error){
	"pre-tool-use-bash": func(in io.Reader) (string, agents.Decision, error) {
		e, err := opencode.DecodeEvent(agents.PreToolUse, in)
		if err != nil {
			return e.StateDir, agents.Decision{}, err
		}
		d, err := claude.GuardBash(e)
		return e.StateDir, d, err
	},
	"pre-tool-use-edit": func(in io.Reader) (string, agents.Decision, error) {
		dir, events, err := opencode.DecodeEdits(agents.PreToolUse, in)
		if err != nil {
			return dir, agents.Decision{}, err
		}
		d, err := claude.GuardEdits(events)
		return dir, d, err
	},
	"pre-tool-use-read": func(in io.Reader) (string, agents.Decision, error) {
		dir, events, err := opencode.DecodeEdits(agents.PreToolUse, in)
		if err != nil {
			return dir, agents.Decision{}, err
		}
		d, err := claude.GuardReads(events)
		return dir, d, err
	},
	"pre-tool-use-agent": func(in io.Reader) (string, agents.Decision, error) {
		e, err := opencode.DecodeEvent(agents.PreToolUse, in)
		if err != nil {
			return e.StateDir, agents.Decision{}, err
		}
		d, err := claude.GuardAgent(e)
		return e.StateDir, d, err
	},
	"context-left": func(in io.Reader) (string, agents.Decision, error) {
		e, err := opencode.DecodeEvent(agents.PostToolBatch, in)
		if err != nil {
			return e.StateDir, agents.Decision{}, err
		}
		d, err := claude.ContextLeft(e)
		return e.StateDir, d, err
	},
	"post-tool-use-search": func(in io.Reader) (string, agents.Decision, error) {
		dir, events, err := opencode.DecodeEdits(agents.PostToolUse, in)
		if err != nil {
			return dir, agents.Decision{}, err
		}
		d, err := claude.GuardSearch(events)
		return dir, d, err
	},
	"user-prompt-submit": func(in io.Reader) (string, agents.Decision, error) {
		e, err := opencode.DecodeEvent(agents.UserPromptSubmit, in)
		if err != nil {
			return e.StateDir, agents.Decision{}, err
		}
		d, err := claude.OnPrompt(e)
		return e.StateDir, d, err
	},
	"subagent-start": func(in io.Reader) (string, agents.Decision, error) {
		e, err := opencode.DecodeEvent(agents.SubagentStart, in)
		if err != nil {
			return e.StateDir, agents.Decision{}, err
		}
		d, err := claude.OnSubagentStart(e)
		return e.StateDir, d, err
	},
	"subagent-stop": func(in io.Reader) (string, agents.Decision, error) {
		e, err := opencode.DecodeEvent(agents.SubagentStop, in)
		if err != nil {
			return e.StateDir, agents.Decision{}, err
		}
		d, err := claude.OnSubagentStop(e)
		return e.StateDir, d, err
	},
	"session-start": func(in io.Reader) (string, agents.Decision, error) {
		e, err := opencode.DecodeEvent(agents.SessionStart, in)
		if err != nil {
			return e.StateDir, agents.Decision{}, err
		}
		d, err := claude.OnSessionStart(e)
		return e.StateDir, d, err
	},
	"pre-compact": func(in io.Reader) (string, agents.Decision, error) {
		e, err := opencode.DecodeEvent(agents.PreCompact, in)
		if err != nil {
			return e.StateDir, agents.Decision{}, err
		}
		d, err := claude.OnPreCompact(e)
		return e.StateDir, d, err
	},
	"post-tool-batch": func(in io.Reader) (string, agents.Decision, error) {
		e, err := opencode.DecodeEvent(agents.PostToolBatch, in)
		if err != nil {
			return e.StateDir, agents.Decision{}, err
		}
		d, err := claude.AfterBatch(e)
		return e.StateDir, d, err
	},
	"stop": func(in io.Reader) (string, agents.Decision, error) {
		e, err := opencode.DecodeEvent(agents.Stop, in)
		if err != nil {
			return e.StateDir, agents.Decision{}, err
		}
		d, err := claude.OnStop(e)
		return e.StateDir, d, err
	},
	"post-tool-use-bash": func(in io.Reader) (string, agents.Decision, error) {
		e, err := opencode.DecodeEvent(agents.PostToolUse, in)
		if err != nil {
			return e.StateDir, agents.Decision{}, err
		}
		d, err := claude.AfterBash(e)
		return e.StateDir, d, err
	},
	"post-tool-use": func(in io.Reader) (string, agents.Decision, error) {
		dir, events, err := opencode.DecodeEdits(agents.PostToolUse, in)
		if err != nil {
			return dir, agents.Decision{}, err
		}
		var found []string
		for _, e := range events {
			d, err := claude.AfterEdit(e)
			if err != nil {
				return dir, agents.Decision{}, err
			}
			for _, text := range []string{d.BlockReason, d.Context} {
				if text != "" {
					found = append(found, text)
				}
			}
		}
		// The call has run, so what would block on Claude Code is a report too.
		return dir, agents.Decision{Context: strings.Join(found, "\n\n")}, nil
	},
}

// runOpenCodeHook logs an error in the config directory the payload names, or the environment's when it cannot be read.
func runOpenCodeHook(event string, stdout io.Writer) int {
	home, _ := os.UserHomeDir()
	dir, _ := opencode.ResolveDir(os.Getenv, home)
	hook := func(in io.Reader, out io.Writer) error {
		named, d, err := openCodeHooks[event](in)
		dir = cmp.Or(named, dir)
		if err != nil {
			return err
		}
		return opencode.EncodeDecision(d, out)
	}
	return answerHook(event, hook, func(event, msg string) {
		if dir != "" {
			_ = hooklog.Append(dir, time.Now(), event, msg)
		}
	}, stdout)
}

func logHookError(event, msg string) {
	home, _ := os.UserHomeDir()
	if a, err := newAdapter(claude.RuntimeID, os.Getenv, home, false); err == nil {
		_ = hooklog.Append(a.ConfigDir(), time.Now(), event, msg)
	}
}

func runInstall(args []string, stdout, stderr io.Writer) int {
	args, runtimeID, ok := takeRuntime("install", args, stderr)
	if !ok {
		return 2
	}
	if runtimeID == opencode.RuntimeID {
		if slices.Contains(args, "--permission-mode") {
			fmt.Fprintln(stderr, "bushi install: --permission-mode does nothing on OpenCode; run it again without it")
			return 2
		}
	}
	var mode string
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] != "--permission-mode" {
			rest = append(rest, args[i])
			continue
		}
		if i+1 == len(args) || !slices.Contains(claude.PermissionModes, args[i+1]) {
			fmt.Fprintf(stderr, "bushi install: --permission-mode takes one of %s\n", strings.Join(claude.PermissionModes, ", "))
			return 2
		}
		i++
		mode = args[i]
	}
	flags, ok := parseFlags("install", rest, stderr, "--dry-run", "--no-context7", "--no-engram", "--no-plan-gate", "--no-worktree-files")
	if !ok {
		return 2
	}
	var output strings.Builder
	out := stdout
	if runtimeID == opencode.RuntimeID {
		out = io.MultiWriter(stdout, &output)
	}
	code := runOperation("install", operations.Install, install.Options{RuntimeID: runtimeID, DryRun: flags["--dry-run"], NoContext7: flags["--no-context7"], NoEngram: flags["--no-engram"], NoPlanGate: flags["--no-plan-gate"], NoWorktreeFiles: flags["--no-worktree-files"], PermissionMode: mode}, out, stderr)
	if code == 0 && !flags["--dry-run"] && tui.Changed(output.String()) {
		fmt.Fprintf(stdout, "%s\nbushi doctor --runtime opencode says whether the plugin has started.\n", opencode.LoadNote)
	}
	return code
}

// takeRuntime takes --runtime and its value out of args; without the flag the runtime is Claude Code.
func takeRuntime(cmd string, args []string, stderr io.Writer) (rest []string, runtimeID string, ok bool) {
	i := slices.Index(args, "--runtime")
	if i < 0 {
		return args, claude.RuntimeID, true
	}
	if i+1 == len(args) || args[i+1] != claude.RuntimeID && args[i+1] != opencode.RuntimeID {
		fmt.Fprintf(stderr, "bushi %s: --runtime takes %s or %s\n", cmd, claude.RuntimeID, opencode.RuntimeID)
		return nil, "", false
	}
	return slices.Concat(args[:i], args[i+2:]), args[i+1], true
}

func runUninstall(args []string, stdout, stderr io.Writer) int {
	args, runtimeID, ok := takeRuntime("uninstall", args, stderr)
	if !ok {
		return 2
	}
	flags, ok := parseFlags("uninstall", args, stderr, "--dry-run", "--yes", "--remove-engram")
	if !ok {
		return 2
	}
	opts := install.Options{RuntimeID: runtimeID, DryRun: flags["--dry-run"], RemoveEngram: flags["--remove-engram"]}
	if !opts.DryRun && !flags["--yes"] {
		if !stdinIsTerminal() {
			fmt.Fprintln(stderr, "bushi uninstall: no terminal to ask on; review the plan with --dry-run, then confirm with --yes")
			return 2
		}
		opts.Confirm = func() (bool, error) { return confirm(stdin, stdout) }
	}
	return runOperation("uninstall", operations.Uninstall, opts, stdout, stderr)
}

func runDoctorAll(flags map[string]bool, stdout, stderr io.Writer) int {
	all, err := operations.DoctorAll(flags["--offline"])
	if err != nil {
		fmt.Fprintf(stderr, "bushi doctor: %v\n", err)
		return 2
	}
	failed := false
	for _, r := range all.Reports {
		failed = failed || r.Report.Failed()
	}
	if flags["--json"] {
		if err := doctor.WriteAllJSON(stdout, all.Reports); err != nil {
			fmt.Fprintf(stderr, "bushi doctor: %v\n", err)
			return 2
		}
	} else if len(all.Reports) == 0 {
		fmt.Fprintf(stdout, "no Bushi install is recorded in %s\n", all.RecordPath)
	} else {
		for _, r := range all.Reports {
			fmt.Fprintf(stdout, "== %s\n", r.ConfigDir)
			r.Report.WriteText(stdout)
		}
	}
	if failed {
		return 1
	}
	return 0
}

func confirm(in io.Reader, out io.Writer) (bool, error) {
	return confirmTo(in, out, "Proceed with this uninstall?")
}

func confirmTo(in io.Reader, out io.Writer, question string) (bool, error) {
	fmt.Fprint(out, question+" [y/N] ")
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes", nil
}

func parseFlags(cmd string, args []string, stderr io.Writer, allowed ...string) (map[string]bool, bool) {
	flags := map[string]bool{}
	for _, a := range args {
		if !slices.Contains(allowed, a) {
			fmt.Fprintf(stderr, "bushi %s: unknown flag %q\n", cmd, a)
			return nil, false
		}
		flags[a] = true
	}
	return flags, true
}

func runDoctor(args []string, stdout, stderr io.Writer) int {
	rest, runtimeID, ok := takeRuntime("doctor", args, stderr)
	if !ok {
		return 2
	}
	named := len(rest) != len(args)
	flags, ok := parseFlags("doctor", rest, stderr, "--json", "--offline", "--all")
	if !ok {
		return 2
	}
	if flags["--all"] && named {
		fmt.Fprintln(stderr, "bushi doctor: --all already checks the installs of every runtime; run it without --runtime")
		return 2
	}
	if flags["--all"] {
		return runDoctorAll(flags, stdout, stderr)
	}
	was := selectedRuntime
	selectedRuntime = runtimeID
	defer func() { selectedRuntime = was }()
	report, err := operations.Doctor(flags["--offline"])
	if err == nil && flags["--json"] {
		err = report.WriteJSON(stdout)
	} else if err == nil {
		report.WriteText(stdout)
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi doctor: %v\n", err)
		return 2
	}
	if report.Failed() {
		return 1
	}
	return 0
}

func runTrial(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "score" {
		return runTrialScore(args[1:], stdout, stderr)
	}
	if len(args) == 3 && args[0] == "grade" {
		return runTrialGrade(args[1], args[2], stdout, stderr)
	}
	runs := len(args) > 1 && args[0] == "compare" && args[1] == "--runs"
	pricesFile := ""
	if runs && len(args) == 6 && args[4] == "--prices" {
		pricesFile, args = args[5], args[:4]
	}
	if !(len(args) == 2 && args[0] == "analyze" || len(args) == 3 && args[0] == "compare" && !runs || len(args) == 4 && runs) {
		fmt.Fprintln(stderr, "bushi trial: use trial analyze <transcript.jsonl>, trial compare <a.jsonl> <b.jsonl>, trial compare --runs <dir-a> <dir-b> [--prices <file>], trial grade <scenario-dir> <runs-dir> or trial score <items.json> <run-dir>... [--rubric <file>]")
		return 2
	}
	if runs {
		var prices trial.Prices
		if pricesFile != "" {
			var err error
			if prices, err = trial.LoadPrices(pricesFile); err != nil {
				fmt.Fprintf(stderr, "bushi trial compare: %v\n", err)
				return 1
			}
		}
		var sides, outcomes [2][][]trial.Metric
		var noOutput [2]int
		lacking, total := 0, 0
		var notIsolated []string
		judged := 0
		for i, dir := range args[2:] {
			sessions, runDirs, skipped, err := trial.LoadRuns(dir)
			if errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(stderr, "bushi trial compare: %v\n", err)
				return 2
			}
			if err != nil {
				fmt.Fprintf(stderr, "bushi trial compare: %v\n", err)
				return 1
			}
			for _, run := range skipped {
				fmt.Fprintf(stderr, "bushi trial compare: skipped %s: no transcript.jsonl\n", run)
			}
			if len(sessions) == 0 {
				fmt.Fprintf(stderr, "bushi trial compare: %s: no run directory holds transcript.jsonl\n", dir)
				return 1
			}
			for j, s := range sessions {
				total++
				if info, err := trial.ReadRunInfo(runDirs[j]); err == nil {
					judged++
					if !info.Isolated() {
						notIsolated = append(notIsolated, runDirs[j])
					}
				} else if !errors.Is(err, os.ErrNotExist) {
					fmt.Fprintf(stderr, "bushi trial compare: %v; isolation not judged\n", err)
				}
				g, err := trial.ReadGrade(runDirs[j])
				if errors.Is(err, os.ErrNotExist) {
					lacking++
				} else if err != nil {
					fmt.Fprintf(stderr, "bushi trial compare: %v\n", err)
					return 1
				}
				outcomes[i] = append(outcomes[i], trial.GradeTotals(g))
				totals := trial.RunTotals(s)
				if pricesFile != "" {
					cost, n, err := trial.RunCost(prices, s)
					if err != nil {
						fmt.Fprintf(stderr, "bushi trial compare: %s: %v\n", pricesFile, err)
						return 1
					}
					explorer, err := trial.ExplorerCost(prices, s)
					if err != nil {
						fmt.Fprintf(stderr, "bushi trial compare: %s: %v\n", pricesFile, err)
						return 1
					}
					totals = append(totals, cost, explorer)
					noOutput[i] += n
				}
				sides[i] = append(sides[i], totals)
			}
		}
		if noOutput[0]+noOutput[1] > 0 {
			fmt.Fprintf(stderr, "bushi trial compare: output tokens missing on %d calls in a and %d in b; their cost counts no output\n", noOutput[0], noOutput[1])
		}
		if lacking == 0 {
			for i := range sides {
				for j := range sides[i] {
					sides[i][j] = append(sides[i][j], outcomes[i][j]...)
				}
			}
		} else if lacking < total {
			fmt.Fprintf(stderr, "bushi trial compare: %d of %d runs lack grade.json; outcome rows left out\n", lacking, total)
		}
		if len(notIsolated) > 0 {
			fmt.Fprintf(stderr, "bushi trial compare: %d of %d runs not isolated from memory files above the work copy: %s\n", len(notIsolated), judged, strings.Join(notIsolated, ", "))
		}
		trial.CompareRuns(stdout, sides[0], sides[1])
		return 0
	}
	var all [][]trial.Session
	for _, path := range args[1:] {
		if _, err := os.Stat(path); err != nil {
			fmt.Fprintf(stderr, "bushi trial %s: %v\n", args[0], err)
			return 2
		}
		sessions, err := trial.Analyze(path)
		if err != nil {
			fmt.Fprintf(stderr, "bushi trial %s: %s: %v\n", args[0], path, err)
			return 1
		}
		all = append(all, sessions)
	}
	if args[0] == "analyze" {
		trial.Write(stdout, all[0])
		dir := filepath.Dir(args[1])
		if info, err := trial.ReadRunInfo(dir); err == nil && !info.Isolated() {
			fmt.Fprintf(stderr, "bushi trial analyze: %s: not isolated from memory files above the work copy\n", filepath.Join(dir, "run.json"))
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(stderr, "bushi trial analyze: %v; isolation not judged\n", err)
		}
	} else {
		trial.Compare(stdout, trial.Metrics(all[0]), trial.Metrics(all[1]))
	}
	return 0
}

func runTrialGrade(scenarioDir, runsDir string, stdout, stderr io.Writer) int {
	for _, p := range []string{scenarioDir, runsDir} {
		if _, err := os.Stat(p); err != nil {
			fmt.Fprintf(stderr, "bushi trial grade: %v\n", err)
			return 2
		}
	}
	grades, skipped, err := trial.GradeRuns(scenarioDir, runsDir)
	if err != nil {
		fmt.Fprintf(stderr, "bushi trial grade: %v\n", err)
		return 1
	}
	for _, run := range skipped {
		fmt.Fprintf(stderr, "bushi trial grade: skipped %s: no transcript.jsonl or run.json\n", run)
	}
	if len(grades) == 0 {
		fmt.Fprintf(stderr, "bushi trial grade: %s: no run directory holds transcript.jsonl and run.json\n", runsDir)
		return 1
	}
	trial.WriteGrades(stdout, grades)
	return 0
}

const trialScoreUsage = "bushi trial score: use trial score <items.json> <run-dir>... [--rubric <file>] [--reassign <file>]"

func runTrialScore(args []string, stdout, stderr io.Writer) int {
	var rubric, reassign string
	var paths []string
	for i := 0; i < len(args); i++ {
		var target *string
		switch args[i] {
		case "--rubric":
			target = &rubric
		case "--reassign":
			target = &reassign
		default:
			paths = append(paths, args[i])
			continue
		}
		if i+1 == len(args) {
			fmt.Fprintln(stderr, trialScoreUsage)
			return 2
		}
		i++
		*target = args[i]
	}
	if len(paths) < 2 {
		fmt.Fprintln(stderr, trialScoreUsage)
		return 2
	}
	items, err := trial.LoadItems(paths[0])
	if err != nil {
		fmt.Fprintf(stderr, "bushi trial score: %s: %v\n", paths[0], err)
		return 2
	}
	reassigned := map[string]map[int]string{}
	if reassign != "" {
		if reassigned, err = trial.LoadReassignments(reassign, items); err != nil {
			fmt.Fprintf(stderr, "bushi trial score: %s: %v\n", reassign, err)
			return 2
		}
	}
	for name := range reassigned {
		if !slices.ContainsFunc(paths[1:], func(dir string) bool { return filepath.Base(filepath.Clean(dir)) == name }) {
			fmt.Fprintf(stderr, "bushi trial score: %s: run %q is none of the run directories\n", reassign, name)
			return 2
		}
	}
	var runs []trial.RunScore
	for _, dir := range paths[1:] {
		// A run the driver aborted (an unmatched dialog, a timeout) leaves no transcript and is rerun, not counted.
		if _, err := os.Stat(filepath.Join(dir, "transcript.jsonl")); errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(stderr, "bushi trial score: skipped %s: no transcript.jsonl\n", dir)
			continue
		}
		r, err := trial.ScoreRun(items, dir, reassigned[filepath.Base(filepath.Clean(dir))])
		if err != nil {
			fmt.Fprintf(stderr, "bushi trial score: %s: %v\n", dir, err)
			return 1
		}
		runs = append(runs, r)
	}
	if len(runs) == 0 {
		fmt.Fprintln(stderr, "bushi trial score: no run directory holds transcript.jsonl")
		return 1
	}
	trial.WriteScores(stdout, runs, trial.Summarize(runs))
	if rubric == "" {
		return 0
	}
	var b bytes.Buffer
	if err := trial.WriteRubric(&b, runs); err == nil {
		err = os.WriteFile(rubric, b.Bytes(), 0o644)
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi trial score: %v\n", err)
		return 1
	}
	return 0
}

func runAnalysis(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 || args[0] != "new" || strings.HasPrefix(args[1], "-") {
		fmt.Fprintln(stderr, "bushi analysis: use analysis new <name>")
		return 2
	}
	path, err := taskdoc.NewAnalysis(repoRoot(), args[1], time.Now().Format(time.DateOnly))
	if path != "" {
		fmt.Fprintf(stdout, "wrote %s\n", path)
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi analysis new: %v\n", err)
		if path != "" {
			return 0
		}
		return 1
	}
	return 0
}

func runTask(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "new" {
		return runTaskNew(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "status" && len(args) <= 2 {
		return runTaskStatus(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "compact" && len(args) <= 2 {
		return runTaskCompact(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "archive" {
		return runTaskArchive(args[1:], stdout, stderr)
	}
	if len(args) == 0 || args[0] != "check" || len(args) > 2 {
		fmt.Fprintf(stderr, "bushi task: unknown subcommand; use task new <name> [--test <command>], task check [<path>], task status [<path>], task compact [<name> | <path>] or task archive [<name>] [--yes] [--dropped]\n")
		return 2
	}
	var results map[string]taskdoc.Result
	var err error
	if len(args) == 2 {
		results, err = checkOne(args[1], taskLimits(stderr))
	} else {
		results, err = risk.CheckDir(filepath.Join(repoRoot(), taskdoc.Dir), taskLimits(stderr))
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi task check: %v\n", err)
		return 2
	}
	paths := slices.Sorted(maps.Keys(results))
	failed := false
	for _, p := range paths {
		r := results[p]
		if len(r.Errors) == 0 && len(r.Warnings) == 0 {
			fmt.Fprintf(stdout, "%s: ok\n", p)
			continue
		}
		failed = failed || len(r.Errors) > 0
		fmt.Fprintf(stderr, "%s:\n%s", p, r.Report(strings.TrimSuffix(filepath.Base(p), ".md")))
		for _, w := range r.Warnings {
			fmt.Fprintf(stderr, "warning: %s\n", w)
		}
	}
	if failed {
		return 1
	}
	return 0
}

func runTaskNew(args []string, stdout, stderr io.Writer) int {
	opts := taskdoc.NewOptions{Repo: repoRoot(), Today: time.Now().Format(time.DateOnly), BudgetSource: "default"}
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--test" && i+1 < len(args):
			i++
			opts.Test = args[i]
		case opts.Name == "" && !strings.HasPrefix(args[i], "-"):
			opts.Name = args[i]
		default:
			opts.Name = ""
			i = len(args)
		}
	}
	if opts.Name == "" {
		fmt.Fprintln(stderr, "bushi task: use task new <name> [--test <command>]")
		return 2
	}
	cfg := bushiConfig(stderr)
	opts.Budget = cfg.Resolve(nil).SliceBudget
	if cfg.Thresholds.SliceBudget != nil {
		opts.BudgetSource = "user"
	}
	path, err := taskdoc.New(opts)
	if path != "" {
		fmt.Fprintf(stdout, "wrote %s\n", path)
		if base := taskdoc.DefaultBranch(opts.Repo); base == "" {
			fmt.Fprintf(stdout, "The default branch is unknown, so base is empty and base-commit is HEAD: write the branch this one starts from and its merge-base; %s names the default branch from now on.\n", taskdoc.DefaultBranchCure(opts.Repo))
		} else {
			// A base that cannot be read has no measured ratio.
			ratio, _ := size.TestRatio(opts.Repo, base)
			fmt.Fprintln(stdout, ratio.Line(base))
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi task new: %v\n", err)
		if path != "" {
			return 0
		}
		return 1
	}
	return 0
}

// checkOne validates path together with its sibling documents, so a shared branch is reported too.
// branchDocument returns the given path, or the task document owning the current branch, with the
// check results of its directory.
func branchDocument(args []string, stderr io.Writer) (root, branch, path string, results map[string]taskdoc.Result, err error) {
	root = repoRoot()
	out, _ := exec.Command("git", "-C", root, "rev-parse", "--abbrev-ref", "HEAD").Output()
	branch = strings.TrimSpace(string(out))
	if len(args) == 1 {
		results, err = checkOne(args[0], taskLimits(stderr))
		return root, branch, args[0], results, err
	}
	// risk.CheckDir adds the path-floor warnings, so status counts what task check reports.
	results, err = risk.CheckDir(filepath.Join(root, taskdoc.Dir), taskLimits(stderr))
	if docs := claude.BranchDocuments(root, branch); len(docs) > 0 {
		p := docs[0]
		if _, ok := results[p]; !ok {
			// A document from another worktree is checked in its own directory, beside its siblings.
			results, err = risk.CheckDir(filepath.Dir(p), taskLimits(stderr))
		}
		return root, branch, p, results, err
	}
	if err == nil {
		err = fmt.Errorf("no task document in %s owns branch %s", taskdoc.Dir, branch)
	}
	return root, branch, "", results, err
}

func runTaskCompact(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && !strings.ContainsRune(args[0], filepath.Separator) && !strings.HasSuffix(args[0], ".md") {
		args = []string{filepath.Join(repoRoot(), taskdoc.Dir, args[0]+".md")}
	}
	root, _, path, results, err := branchDocument(args, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "bushi task compact: %v\n", err)
		return 2
	}
	if len(results[path].Errors) > 0 {
		fmt.Fprintf(stderr, "bushi task compact: %s has errors; run bushi task check %s and fix them first\n", path, path)
		return 1
	}
	_, hadFlat := taskdoc.FlatArchive(path)
	moved, archive, err := taskdoc.Compact(root, path)
	if err != nil {
		fmt.Fprintf(stderr, "bushi task compact: %v\n", err)
		return 1
	}
	if moved == 0 && hadFlat {
		fmt.Fprintf(stdout, "%s: moved the flat Log archive to %s; no Log entries to move\n", path, archive)
		return 0
	}
	if moved == 0 {
		fmt.Fprintf(stdout, "%s: nothing to compact; L1, the last 10 Log entries and the latest evidence of each spec always stay\n", path)
		return 0
	}
	fmt.Fprintf(stdout, "%s: moved %d Log entries to %s\n", path, moved, archive)
	return 0
}

func runTaskStatus(args []string, stdout, stderr io.Writer) int {
	root, branch, path, results, err := branchDocument(args, stderr)
	in := status.Input{Repo: root, Branch: branch, Path: path}
	if err == nil {
		in.Src, err = os.ReadFile(in.Path)
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi task status: %v\n", err)
		return 2
	}
	in.Result = results[in.Path]
	if in.Base = taskdoc.FrontmatterValue(in.Src, "base"); in.Base == "" {
		in.Base = taskdoc.DefaultBranch(root)
	}
	status.Write(stdout, in)
	if len(in.Result.Errors) > 0 {
		return 1
	}
	return 0
}

// taskLimits are the task-document size limits from the Bushi config, else the defaults.
func taskLimits(stderr io.Writer) taskdoc.Limits {
	return taskdoc.LimitsFrom(bushiConfig(stderr).Resolve(nil))
}

// bushiConfig is the Bushi config, or an empty one after telling the user why it could not be read.
func bushiConfig(stderr io.Writer) *config.Config {
	adapter, _, err := resolve()
	if err != nil {
		return &config.Config{}
	}
	cfg, err := config.LoadFor(adapter.ConfigDir(), adapter.Features().OwnEfforts)
	if err != nil {
		fmt.Fprintf(stderr, "bushi: %v; using the default limits\n", err)
		return &config.Config{}
	}
	return cfg
}

const (
	evidenceUsage = "bushi evidence isolation <transcript.jsonl> [--repo <dir>]"
	pruneUsage    = "bushi evidence prune [--yes] [--all] [--older-than <days>] [--closed] [--repo <dir>]"
)

func runEvidence(args []string, stdout, stderr io.Writer) int {
	repo := "."
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--repo" && i+1 < len(args) {
			repo = args[i+1]
			i++
			continue
		}
		rest = append(rest, args[i])
	}
	if len(rest) > 0 && rest[0] == "prune" {
		return runEvidencePrune(rest[1:], repo, stdout, stderr)
	}
	if len(rest) != 2 || rest[0] != "isolation" {
		fmt.Fprintf(stderr, "usage: %s\n", evidenceUsage)
		if len(rest) == 0 || rest[0] != "isolation" {
			fmt.Fprintf(stderr, "       %s\n", pruneUsage)
		}
		return 2
	}
	r, err := evidence.Isolation(rest[1], repo)
	if err != nil {
		fmt.Fprintf(stderr, "bushi evidence isolation: %v\n", err)
		return 2
	}
	outside := func() {
		for _, o := range r.Outside {
			fmt.Fprintf(stdout, "  outside repository: %s (%s, call %d)\n", o.Target, o.Tool, o.Call)
		}
	}
	if r.Isolated() {
		fmt.Fprintf(stdout, "%s: isolated (%d tool call%s)\n", rest[1], r.Calls, plural(r.Calls))
		outside()
		return 0
	}
	fmt.Fprintf(stdout, "%s: NOT isolated: %d read%s of the implementation, tests or diffs\n", rest[1], len(r.Leaks), plural(len(r.Leaks)))
	for _, l := range r.Leaks {
		fmt.Fprintf(stdout, "  - %s %s (%s, call %d)\n", l.Kind, l.Target, l.Tool, l.Call)
	}
	outside()
	return 1
}

func runEvidencePrune(args []string, repo string, stdout, stderr io.Writer) int {
	yes, all, closed, days := false, false, false, 30
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--yes":
			yes = true
		case args[i] == "--all":
			all = true
		case args[i] == "--closed":
			closed = true
		case args[i] == "--older-than" && i+1 < len(args):
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 0 {
				fmt.Fprintf(stderr, "bushi evidence prune: --older-than takes a whole number of days, not %q\nusage: %s\n", args[i+1], pruneUsage)
				return 2
			}
			days = n
			i++
		default:
			fmt.Fprintf(stderr, "usage: %s\n", pruneUsage)
			return 2
		}
	}
	r, err := evidence.PlanPrune(repo, days, all, closed, time.Now())
	if err != nil {
		fmt.Fprintf(stderr, "bushi evidence prune: %v\n", err)
		return 2
	}
	if len(r.Entries) == 0 {
		fmt.Fprintf(stdout, "No evidence folders under %s.\n", r.Root)
		return 0
	}
	fmt.Fprintf(stdout, "Evidence folders under %s:\n", r.Root)
	fmt.Fprintf(stdout, "Pull request states: %s.\n", r.Forge)
	count, total := 0, int64(0)
	for _, e := range r.Entries {
		action := "keep"
		switch {
		case e.Refused:
			action = "refused"
		case e.Remove:
			action = "prune"
			if all {
				action = "remove"
			}
			count++
			total += e.Freed
		}
		fmt.Fprintf(stdout, "  %s %s (%s): %s\n", action, e.Name, byteSize(e.Size), e.Reason)
		if e.Remove && !all {
			fmt.Fprintf(stdout, "      %s: %d media file%s and %d scratch folder%s; keeps %s of text\n", byteSize(e.Freed), e.Media, plural(e.Media), e.Scratch, plural(e.Scratch), byteSize(e.Size-e.Freed))
		}
	}
	what := fmt.Sprintf("the media and scratch of %d folder%s, %s", count, plural(count), byteSize(total))
	if all {
		what = fmt.Sprintf("%d whole folder%s, %s", count, plural(count), byteSize(total))
	}
	if !yes {
		fmt.Fprintf(stdout, "Would delete %s; run with --yes to delete.\n", what)
		return 0
	}
	if err := r.Delete(); err != nil {
		fmt.Fprintf(stderr, "bushi evidence prune: %v\n", err)
		return 2
	}
	fmt.Fprintf(stdout, "Deleted %s.\n", what)
	return 0
}

func byteSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	v, unit := float64(n)/1024, "KB"
	for _, u := range []string{"MB", "GB", "TB"} {
		if v < 1024 {
			break
		}
		v, unit = v/1024, u
	}
	return fmt.Sprintf("%.1f %s", v, unit)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func checkOne(path string, limits taskdoc.Limits) (map[string]taskdoc.Result, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	all, err := risk.CheckDir(filepath.Dir(path), limits)
	if err != nil {
		return nil, err
	}
	r, ok := all[filepath.Join(filepath.Dir(path), filepath.Base(path))]
	if !ok {
		r = taskdoc.CheckWith(strings.TrimSuffix(filepath.Base(path), ".md"), src, limits)
	}
	return map[string]taskdoc.Result{path: r}, nil
}

func runRisk(args []string, stdout, stderr io.Writer) int {
	base := ""
	switch {
	case len(args) == 2 && args[0] == "--base":
		base = args[1]
	case len(args) == 1 && args[0] == "--unverified":
		report, err := claude.UnverifiedReport(repoRoot())
		if err != nil {
			fmt.Fprintf(stderr, "bushi risk: %v\n", err)
			return 2
		}
		fmt.Fprint(stdout, report)
		return 0
	case len(args) != 0:
		bad := args[0]
		if bad == "--unverified" {
			bad = args[1]
		}
		fmt.Fprintf(stderr, "bushi risk: unknown flag %q; use risk [--base <ref>] [--unverified]\n", bad)
		return 2
	}
	root := repoRoot()
	if base == "" {
		out, _ := exec.Command("git", "-C", root, "rev-parse", "--abbrev-ref", "HEAD").Output()
		base = risk.Base(root, claude.BranchDocuments(root, strings.TrimSpace(string(out)))...)
	}
	paths, err := risk.ChangedPaths(root, base)
	if err != nil {
		fmt.Fprintf(stderr, "bushi risk: %v\n", err)
		return 2
	}
	findings := risk.Classify(paths)
	if len(findings) == 0 {
		fmt.Fprintf(stdout, "no high-risk paths since %s; declare the risk yourself\n", base)
		return 0
	}
	byItem := map[int][]string{}
	for _, f := range findings {
		byItem[f.Item] = append(byItem[f.Item], f.Class+": "+f.Path)
	}
	for _, item := range slices.Sorted(maps.Keys(byItem)) {
		fmt.Fprintf(stdout, "Risk: item %d (%s)\n", item, strings.Join(byItem[item], ", "))
	}
	return 0
}

func repoRoot() string {
	if out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	cwd, _ := os.Getwd()
	return cwd
}

// selectedRuntime is the runtime commands act on: Claude Code, until the menu opens an install of another.
var selectedRuntime = claude.RuntimeID

func resolve() (install.Adapter, string, error) { return resolveRuntime(selectedRuntime) }

func resolveRuntime(runtimeID string) (install.Adapter, string, error) {
	home, _ := os.UserHomeDir()
	a, err := newAdapter(runtimeID, os.Getenv, home, false)
	if err != nil {
		return nil, "", err
	}
	self, err := os.Executable()
	if err == nil {
		self = selfpath.Stable(os.Args[0], self, exec.LookPath)
	}
	return a, self, err
}

// newAdapter builds the runtime's adapter for the config directory getenv names, read as the process
// environment; probe turns on doctor's network checks.
func newAdapter(runtimeID string, getenv func(string) string, home string, probe bool) (install.Adapter, error) {
	switch runtimeID {
	case claude.RuntimeID:
		root, err := claude.ResolveRoot(getenv, home)
		if err != nil {
			return nil, err
		}
		cwd, _ := os.Getwd()
		a := claude.Adapter{Root: root, Version: claude.CommandVersion, Getenv: getenv, Home: home, GOOS: runtime.GOOS, Cwd: cwd, ManagedDir: claude.ManagedDir(runtime.GOOS)}
		if probe {
			a.Probe = claude.HTTPProbe
		}
		return a, nil
	case opencode.RuntimeID:
		dir, err := opencode.ResolveDir(getenv, home)
		if err != nil {
			return nil, err
		}
		catalog := sync.OnceValues(func() ([]content.Model, error) {
			cwd, err := os.Getwd()
			if err != nil {
				return nil, err
			}
			return opencode.ReadModels(context.Background(), cwd)
		})
		return opencode.Adapter{Dir: dir, Version: opencode.CommandVersion, Catalog: catalog}, nil
	}
	return nil, fmt.Errorf("%w %q", errUnknownRuntime, runtimeID)
}

var errUnknownRuntime = errors.New("unknown runtime")

func engramDeps(home string) engram.Deps {
	server := engram.ServerFromEnv(os.Getenv)
	return engram.Deps{Run: execrun.Exec, LookPath: exec.LookPath, HTTP: http.DefaultClient, ReleaseURL: engram.LatestRelease,
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, PathEnv: os.Getenv("PATH"), ModeFile: engram.ModeFilePath(os.Getenv, home), Repo: engram.Repo, Server: &server}
}

func runOperation(cmd string, op func(install.Options) error, opts install.Options, stdout, stderr io.Writer) int {
	opts.Out = stdout
	if err := op(opts); err != nil {
		fmt.Fprintf(stderr, "bushi %s: %v\n", cmd, err)
		return 1
	}
	return 0
}

var upgradeDeps = func() selfupdate.Deps {
	exe, _ := os.Executable()
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		resolved = exe
	}
	return selfupdate.Deps{HTTP: &http.Client{Timeout: 2 * time.Minute}, Run: execrun.Exec, Stream: execrun.Stream, LookPath: exec.LookPath,
		Writable: selfupdate.Writable, Repo: selfupdate.Repo, Version: version, Resolved: resolved,
		Stable: selfpath.Stable(os.Args[0], exe, exec.LookPath), GOOS: runtime.GOOS, GOARCH: runtime.GOARCH}
}

// The replaced binary learns from these that it runs the second half of bushi upgrade, and from
// upgradeMenuEnv that the menu started it, so it runs that half in the menu.
const (
	upgradeLockFDEnv = "BUSHI_UPGRADE_LOCK_FD"
	upgradeFromEnv   = "BUSHI_UPGRADE_FROM"
	upgradeMenuEnv   = "BUSHI_UPGRADE_MENU"
)

// execUpgraded runs the new binary through the stable path with the lock descriptor inherited; it returns only on failure.
var execUpgraded = func(stable string, lock *os.File, from string, menu bool) error {
	if err := globalrecord.Inherit(lock); err != nil {
		return err
	}
	return syscall.Exec(stable, []string{stable, "upgrade"}, handoffEnv(lock.Fd(), from, menu))
}

// handoffEnv is this process's environment plus what the replaced binary reads; the menu flag comes
// only from menu, never from the inherited environment.
func handoffEnv(fd uintptr, from string, menu bool) []string {
	env := slices.DeleteFunc(os.Environ(), func(e string) bool { return strings.HasPrefix(e, upgradeMenuEnv+"=") })
	env = append(env, fmt.Sprintf("%s=%d", upgradeLockFDEnv, fd), upgradeFromEnv+"="+from)
	if menu {
		env = append(env, upgradeMenuEnv+"=1")
	}
	return env
}

func runUpgrade(args []string, stdout, stderr io.Writer) int {
	flags, ok := parseFlags("upgrade", args, stderr, "--check", "--dry-run")
	if !ok {
		return 2
	}
	if flags["--check"] && flags["--dry-run"] {
		fmt.Fprintf(stderr, "bushi upgrade: give at most one of --check or --dry-run\n\n%s", usage)
		return 2
	}
	if !flags["--check"] && !flags["--dry-run"] {
		return runUpgradeApply(stdout, stderr)
	}
	report, err := operations.CheckUpdate(context.Background())
	if flags["--check"] {
		return selfupdate.WriteCheck(stdout, report, err)
	}
	var installs []string
	var skipped []selfupdate.Skipped
	home, _ := os.UserHomeDir()
	if dir, derr := globalrecord.Dir(os.Getenv, home); derr == nil {
		if record, lerr := globalrecord.Load(dir); lerr == nil {
			installs, skipped = dryRunInstalls(record)
		}
	}
	return selfupdate.WriteDryRun(stdout, report, err, installs, skipped)
}

// adapterFor builds the adapter of a recorded install's runtime for its config directory; a runtime this
// bushi does not know gets base's, as every recorded install did before the record was read for it.
func adapterFor(base install.Adapter, i globalrecord.Install, home string, probe bool) (install.Adapter, error) {
	a, err := newAdapter(i.Runtime, recordedEnv(i.Runtime, i.ConfigDir), home, probe)
	if errors.Is(err, errUnknownRuntime) {
		return newAdapter(base.RuntimeID(), recordedEnv(base.RuntimeID(), i.ConfigDir), home, probe)
	}
	return a, err
}

// recordedEnv is the process environment as if the variable that names runtimeID's directory named configDir.
func recordedEnv(runtimeID, configDir string) func(string) string {
	return func(k string) string {
		if k == dirEnv(runtimeID) {
			return configDir
		}
		return os.Getenv(k)
	}
}

// dirEnv is the variable that names runtimeID's config directory, empty for a runtime this bushi does not know.
func dirEnv(runtimeID string) string {
	switch runtimeID {
	case claude.RuntimeID:
		return "CLAUDE_CONFIG_DIR"
	case opencode.RuntimeID:
		return "OPENCODE_CONFIG_DIR"
	}
	return ""
}

// dryRunInstalls lists the recorded installs upgrade would converge and skip; when this bushi cannot
// be resolved it lists every install as converged rather than calling them all foreign.
func dryRunInstalls(record *globalrecord.Record) ([]string, []selfupdate.Skipped) {
	_, self, err := resolve()
	if err != nil {
		var all []string
		for _, i := range record.Installs {
			all = append(all, i.ConfigDir)
		}
		return all, nil
	}
	return ownInstalls(record, self)
}

// ownInstalls splits the recorded installs into those whose hooks run self and those of another bushi.
func ownInstalls(record *globalrecord.Record, self string) (own []string, skipped []selfupdate.Skipped) {
	for _, i := range record.Installs {
		if bin := foreignBinary(i.Runtime, i.ConfigDir, self); bin != "" {
			skipped = append(skipped, selfupdate.Skipped{Dir: i.ConfigDir, Binary: bin, Plugin: i.Runtime == opencode.RuntimeID})
		} else {
			own = append(own, i.ConfigDir)
		}
	}
	return own, skipped
}

// foreignBinary is the other bushi that an install runs, empty when it runs self or a bushi that is gone.
func foreignBinary(runtimeID, configDir, self string) string {
	if runtimeID == opencode.RuntimeID {
		return install.AnotherBinary(opencode.PluginBinary(configDir), self)
	}
	return install.ForeignHooks(configDir, self)
}

// convergeRecorded converges every install the global record lists whose hooks run this bushi, under
// the global lock the caller holds; installs of another bushi are skipped and named.
func convergeRecorded(recordDir string, stdout io.Writer) (converged []string, skipped []selfupdate.Skipped, failed []ops.InstallFailure, err error) {
	record, err := globalrecord.Load(recordDir)
	if err != nil {
		return nil, nil, nil, err
	}
	base, self, err := resolve()
	if err != nil {
		return nil, nil, nil, err
	}
	home, _ := os.UserHomeDir()
	dirs, skipped := ownInstalls(record, self)
	runtimes := map[string]string{}
	for _, i := range record.Installs {
		runtimes[i.ConfigDir] = i.Runtime
	}
	for _, s := range skipped {
		fmt.Fprintf(stdout, "skipped %s: %s %s\n", s.Dir, s.Runs(), s.Binary)
	}
	selfupdate.ConvergeAll(stdout, dirs, func(dir string) error {
		a, err := adapterFor(base, globalrecord.Install{ConfigDir: dir, Runtime: runtimes[dir]}, home, false)
		if err == nil {
			err = install.Install(install.Options{Adapter: a, BushiPath: self, RecordDir: recordDir, RecordLocked: true, Engram: engramDeps(home), Out: io.Discard})
		}
		if err != nil {
			failed = append(failed, ops.InstallFailure{Dir: dir, Err: err})
		} else {
			converged = append(converged, dir)
		}
		return err
	})
	return converged, skipped, failed, nil
}

func runUpgradeApply(stdout, stderr io.Writer) int {
	home, _ := os.UserHomeDir()
	recordDir, err := globalrecord.Dir(os.Getenv, home)
	if err != nil {
		fmt.Fprintf(stderr, "bushi upgrade: %v\n", err)
		return selfupdate.ExitFailed
	}
	if fd := os.Getenv(upgradeLockFDEnv); fd != "" {
		return finishUpgrade(recordDir, fd, os.Getenv(upgradeFromEnv), stdout, stderr)
	}
	lock, release, err := globalrecord.LockHandle(recordDir, 5*time.Second)
	if err != nil {
		fmt.Fprintf(stderr, "bushi upgrade: %v\n", err)
		return selfupdate.ExitFailed
	}
	defer release()
	d := upgradeDeps()
	// Only the menu shows brew's output; the command line keeps it buffered.
	d.Stream = func(ctx context.Context, argv []string, timeout time.Duration, _ io.Writer) (execrun.Result, error) {
		return d.Run(ctx, argv, timeout)
	}
	o := selfupdate.Apply(context.Background(), d, stdout)
	if o.Code != selfupdate.ExitOK {
		return o.Code
	}
	if !o.Replaced {
		return convergeAndReport(recordDir, "", stdout, stderr)
	}
	fmt.Fprintf(stderr, "bushi upgrade: %v\n", handOff(d.Stable, lock, o, false))
	return selfupdate.ExitFailed
}

// handOff execs the replaced binary with the global lock, asking it to open the menu when menu is set;
// it returns only when that failed.
func handOff(stable string, lock *os.File, o selfupdate.Outcome, menu bool) error {
	err := execUpgraded(stable, lock, o.From, menu)
	runtime.KeepAlive(lock)
	return fmt.Errorf("bushi %s is installed, but it could not start (%v); run bushi upgrade again", o.To, err)
}

// Upgrade is bushi upgrade for the menu. It holds the global lock until it returns or, when the binary
// was replaced, until the handoff passes the lock to the new binary.
func (cliOps) Upgrade(out io.Writer) (ops.Upgraded, error) {
	home, _ := os.UserHomeDir()
	recordDir, err := globalrecord.Dir(os.Getenv, home)
	if err != nil {
		return ops.Upgraded{}, err
	}
	lock, release, err := globalrecord.LockHandle(recordDir, 5*time.Second)
	if err != nil {
		return ops.Upgraded{}, err
	}
	d := upgradeDeps()
	last := &lastLine{w: out}
	o := selfupdate.Apply(context.Background(), d, last)
	switch {
	case o.Code == selfupdate.ExitManual:
		release()
		return ops.Upgraded{Reason: o.Installed.Reason, Command: o.Installed.Command}, nil
	case o.Code != selfupdate.ExitOK:
		release()
		return ops.Upgraded{}, errors.New(last.line)
	case o.Replaced:
		return ops.Upgraded{From: o.From, To: o.To, Handoff: func() error {
			defer release()
			return handOff(d.Stable, lock, o, true)
		}}, nil
	}
	defer release()
	// Install's subprocesses read the runtimes' variables, which the menu may point at one install; the run
	// screen accepts no key that could change them meanwhile.
	runtimeID, dir := selectedRuntime, os.Getenv(dirEnv(selectedRuntime))
	restoreShellConfigDir()
	defer func() {
		selectedRuntime = runtimeID
		setOrUnset(dirEnv(runtimeID), dir)
	}()
	return refreshInstalls(recordDir, out)
}

// lastLine passes writes through to w and keeps the last non-blank line, which says why Apply failed.
type lastLine struct {
	w    io.Writer
	line string
}

func (l *lastLine) Write(p []byte) (int, error) {
	for _, s := range strings.Split(string(p), "\n") {
		if s = strings.TrimSpace(s); s != "" {
			l.line = s
		}
	}
	return l.w.Write(p)
}

// finishUpgrade is the replaced binary's half: it takes over the inherited lock, then converges, on
// the menu's run screen when the menu started the upgrade and the terminal can show it.
func finishUpgrade(recordDir, fd, from string, stdout, stderr io.Writer) int {
	menu := os.Getenv(upgradeMenuEnv) != ""
	os.Unsetenv(upgradeLockFDEnv)
	os.Unsetenv(upgradeFromEnv)
	os.Unsetenv(upgradeMenuEnv)
	n, err := strconv.ParseUint(fd, 10, 32)
	var release func()
	if err == nil {
		release, err = globalrecord.Adopt(recordDir, uintptr(n))
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi upgrade: bushi %s is installed, but it could not take over the lock (%v); run bushi install in each config directory\n", version, err)
		return selfupdate.ExitFailed
	}
	if menu && stdinIsTerminal() && stdoutIsTerminal() {
		return openTUI(tui.AfterUpgrade(operations, func(out io.Writer) (ops.Upgraded, error) {
			// The menu that opens next takes the lock for its own operations.
			defer release()
			fmt.Fprintf(out, "upgraded bushi %s -> %s\n", from, version)
			u, err := refreshInstalls(recordDir, out)
			u.From, u.To = from, version
			return u, err
		}), stderr)
	}
	defer release()
	fmt.Fprintf(stdout, "upgraded bushi %s -> %s\n", from, version)
	return convergeAndReport(recordDir, from, stdout, stderr)
}

// upgradeEngram is replaced in tests, which must not reach the Engram release server.
var upgradeEngram = func(recordDir string) engram.Upgraded {
	home, _ := os.UserHomeDir()
	return engram.Upgrade(context.Background(), engramDeps(home), engram.BinDir(recordDir))
}

func convergeAndReport(recordDir, from string, stdout, stderr io.Writer) int {
	u, err := refreshInstalls(recordDir, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "bushi upgrade: %v\n", err)
		return selfupdate.ExitFailed
	}
	u.From = from
	if notes := tui.UpgradeNotes(u); len(notes) > 0 {
		fmt.Fprintf(stdout, "\n%s\n", strings.Join(notes, "\n"))
	}
	if len(u.Failed) > 0 {
		return selfupdate.ExitFailed
	}
	return selfupdate.ExitOK
}

// refreshInstalls upgrades engram, then converges every recorded install of this bushi, under the global lock the
// caller holds, writing what it did to out.
func refreshInstalls(recordDir string, out io.Writer) (ops.Upgraded, error) {
	e := upgradeEngram(recordDir)
	if e.Replaced != nil {
		if err := recordReplacedEngram(recordDir, *e.Replaced); err != nil {
			e.Notes = append(e.Notes, fmt.Sprintf("could not record the new engram hash (%v); bushi uninstall --remove-engram will refuse to remove it", err))
		}
	}
	writeEngramUpgrade(out, e)
	u := ops.Upgraded{Notes: e.Notes}
	if e.From != e.To {
		u.EngramFrom, u.EngramTo = e.From, e.To
	}
	var err error
	u.Converged, u.Skipped, u.Failed, err = convergeRecorded(recordDir, out)
	if record, err := globalrecord.Load(recordDir); err == nil {
		for _, i := range record.Installs {
			if slices.Contains(u.Converged, i.ConfigDir) && !slices.Contains(u.Runtimes, i.Runtime) {
				u.Runtimes = append(u.Runtimes, i.Runtime)
			}
		}
	}
	return u, err
}

func writeEngramUpgrade(w io.Writer, u engram.Upgraded) {
	switch {
	case u.From == "" && u.To == "":
	case u.From != u.To:
		fmt.Fprintf(w, "upgraded engram %s -> %s\n", u.From, u.To)
	case u.Current:
		fmt.Fprintf(w, "engram %s is current\n", u.From)
	default:
		fmt.Fprintf(w, "engram %s was not upgraded\n", u.From)
	}
	for _, n := range u.Notes {
		fmt.Fprintf(w, "warning: %s\n", n)
	}
}

// recordReplacedEngram runs after the rename, so a crash in between leaves the old hash and
// --remove-engram refuses: the safe failure.
func recordReplacedEngram(recordDir string, b engram.ReplacedBinary) error {
	r, err := globalrecord.Load(recordDir)
	if err != nil {
		return err
	}
	if !r.SetReplacedEngramHash(b.Path, b.Hash) {
		return nil
	}
	return globalrecord.Save(recordDir, r)
}

func doctorUpgrade() doctor.Upgrade {
	exe, err := os.Executable()
	if err != nil {
		return doctor.Upgrade{}
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return doctor.Upgrade{Version: version, Resolved: exe, LookPath: exec.LookPath}
}
