package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/hooklog"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/status"
	"github.com/pavp/bushi/internal/taskdoc"
	"golang.org/x/term"
)

// version is set at build time with -ldflags "-X main.version=<tag>".
var version = "dev"

var (
	stdin           io.Reader = os.Stdin
	stdinIsTerminal           = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
)

const usage = `Usage: bushi <command>

Commands:
  install [--dry-run] [--no-context7]
                                Install or converge Bushi in the Claude Code config directory;
                                --no-context7 skips the Context7 docs server, and the choice is kept
  uninstall [--dry-run] [--yes] Remove what Bushi installed, restoring overwritten values;
                                asks before changing anything unless --yes is given
  doctor [--json] [--offline]   Report, without changing anything, whether Bushi works as installed;
                                exits 1 when a check fails; --json prints a versioned report;
                                --offline skips the Context7 reachability check
  task new <name> [--test <command>]
                                Write the unfilled task document .bushi/tasks/<name>.md for the
                                current feature branch and keep .bushi/ out of git
  task check [<path>]           Validate the task documents in .bushi/tasks, or the given file;
                                exits 1 when a document has errors
  task status [<path>]          Show the progress of the current branch's task document, or the given
                                file: tasks done, the next task, the current slice's committed size
                                against its budget, and the check result; exits 1 when it has errors
  risk [--base <ref>]           Name the high-risk items the changed paths raise (migrations, auth,
                                CI, dependency manifests) since the task document's base-commit,
                                or the merge-base with the default branch
  help                          Show this help
  version                       Print the Bushi version
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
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
	case "task":
		return runTask(args[1:], stdout, stderr)
	case "hook":
		return runHook(args[1:], stdout)
	default:
		fmt.Fprintf(stderr, "bushi: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

var hooks = map[string]func(io.Reader, io.Writer) error{
	"post-tool-use":      claude.PostToolUse,
	"post-tool-use-bash": claude.PostToolUseBash,
	"post-tool-batch":    claude.PostToolBatch,
	"session-start":      claude.SessionStart,
}

// runHook fails open: an unknown event (one retired after an upgrade), an error or a panic exits 0
// with empty stdout, so a hook never breaks a session or reaches Claude as a validation finding.
// Errors and panics go to the hook log instead.
func runHook(args []string, stdout io.Writer) (code int) {
	if len(args) == 0 || hooks[args[0]] == nil {
		return 0
	}
	defer func() {
		if r := recover(); r != nil {
			logHookError(args[0], fmt.Sprintf("panic: %v", r))
			code = 0
		}
	}()
	var out bytes.Buffer
	if err := hooks[args[0]](stdin, &out); err != nil {
		logHookError(args[0], err.Error())
		return 0
	}
	stdout.Write(out.Bytes())
	return 0
}

func logHookError(event, msg string) {
	home, _ := os.UserHomeDir()
	if root, err := claude.ResolveRoot(os.Getenv, home); err == nil {
		_ = hooklog.Append(root.Dir, time.Now(), event, msg)
	}
}

func runInstall(args []string, stdout, stderr io.Writer) int {
	flags, ok := parseFlags("install", args, stderr, "--dry-run", "--no-context7")
	if !ok {
		return 2
	}
	return runOperation("install", install.Install, install.Options{DryRun: flags["--dry-run"], NoContext7: flags["--no-context7"]}, stdout, stderr)
}

func runUninstall(args []string, stdout, stderr io.Writer) int {
	flags, ok := parseFlags("uninstall", args, stderr, "--dry-run", "--yes")
	if !ok {
		return 2
	}
	opts := install.Options{DryRun: flags["--dry-run"]}
	if !opts.DryRun && !flags["--yes"] {
		if !stdinIsTerminal() {
			fmt.Fprintln(stderr, "bushi uninstall: no terminal to ask on; review the plan with --dry-run, then confirm with --yes")
			return 2
		}
		opts.Confirm = func() (bool, error) { return confirm(stdin, stdout) }
	}
	return runOperation("uninstall", install.Uninstall, opts, stdout, stderr)
}

func confirm(in io.Reader, out io.Writer) (bool, error) {
	fmt.Fprint(out, "Proceed with this uninstall? [y/N] ")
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
	flags, ok := parseFlags("doctor", args, stderr, "--json", "--offline")
	if !ok {
		return 2
	}
	adapter, self, err := resolve()
	if !flags["--offline"] {
		adapter.Probe = claude.HTTPProbe
	}
	var report doctor.Report
	if err == nil {
		report, err = doctor.Run(doctor.Options{Adapter: adapter, BushiPath: self, Path: os.Getenv("PATH")})
	}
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

func runTask(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "new" {
		return runTaskNew(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "status" && len(args) <= 2 {
		return runTaskStatus(args[1:], stdout, stderr)
	}
	if len(args) == 0 || args[0] != "check" || len(args) > 2 {
		fmt.Fprintf(stderr, "bushi task: unknown subcommand; use task new <name> [--test <command>], task check [<path>] or task status [<path>]\n")
		return 2
	}
	var results map[string]taskdoc.Result
	var err error
	if len(args) == 2 {
		results, err = checkOne(args[1])
	} else {
		results, err = taskdoc.CheckDir(filepath.Join(repoRoot(), taskdoc.Dir))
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
	opts.Budget = content.DefaultThresholds.SliceBudget
	if adapter, _, err := resolve(); err == nil {
		if cfg, err := config.Load(adapter.ConfigDir()); err == nil {
			opts.Budget = cfg.Resolve(nil).SliceBudget
			if cfg.Thresholds.SliceBudget != nil {
				opts.BudgetSource = "user"
			}
		}
	}
	path, err := taskdoc.New(opts)
	if path != "" {
		fmt.Fprintf(stdout, "wrote %s\n", path)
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
func runTaskStatus(args []string, stdout, stderr io.Writer) int {
	root := repoRoot()
	branch, _ := exec.Command("git", "-C", root, "rev-parse", "--abbrev-ref", "HEAD").Output()
	in := status.Input{Repo: root, Branch: strings.TrimSpace(string(branch))}
	var results map[string]taskdoc.Result
	var err error
	if len(args) == 1 {
		in.Path = args[0]
		results, err = checkOne(in.Path)
	} else {
		results, err = taskdoc.CheckDir(filepath.Join(root, taskdoc.Dir))
		for _, p := range slices.Sorted(maps.Keys(results)) {
			src, _ := os.ReadFile(p)
			if taskdoc.Owns(taskdoc.FrontmatterValue(src, "branch"), in.Branch) {
				in.Path = p
				break
			}
		}
		if err == nil && in.Path == "" {
			err = fmt.Errorf("no task document in %s owns branch %s", taskdoc.Dir, in.Branch)
		}
	}
	if err == nil {
		in.Src, err = os.ReadFile(in.Path)
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi task status: %v\n", err)
		return 2
	}
	in.Result = results[in.Path]
	status.Write(stdout, in)
	if len(in.Result.Errors) > 0 {
		return 1
	}
	return 0
}

func checkOne(path string) (map[string]taskdoc.Result, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	all, err := taskdoc.CheckDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	r, ok := all[filepath.Join(filepath.Dir(path), filepath.Base(path))]
	if !ok {
		r = taskdoc.Check(strings.TrimSuffix(filepath.Base(path), ".md"), src)
	}
	return map[string]taskdoc.Result{path: r}, nil
}

func runRisk(args []string, stdout, stderr io.Writer) int {
	base := ""
	switch {
	case len(args) == 2 && args[0] == "--base":
		base = args[1]
	case len(args) != 0:
		fmt.Fprintf(stderr, "bushi risk: unknown flag %q; use risk [--base <ref>]\n", args[0])
		return 2
	}
	root := repoRoot()
	if base == "" {
		base = riskBase(root)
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

// riskBase is the base-commit of the current branch's task document, else the merge-base with the default branch.
func riskBase(root string) string {
	branch, _ := exec.Command("git", "-C", root, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if results, err := taskdoc.CheckDir(filepath.Join(root, taskdoc.Dir)); err == nil {
		for _, p := range slices.Sorted(maps.Keys(results)) {
			src, err := os.ReadFile(p)
			if err == nil && taskdoc.Owns(taskdoc.FrontmatterValue(src, "branch"), strings.TrimSpace(string(branch))) {
				if c := taskdoc.FrontmatterValue(src, "base-commit"); c != "" {
					return c
				}
			}
		}
	}
	if out, err := exec.Command("git", "-C", root, "merge-base", "HEAD", taskdoc.DefaultBranch(root)).Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return "HEAD"
}

func repoRoot() string {
	if out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	cwd, _ := os.Getwd()
	return cwd
}

func resolve() (claude.Adapter, string, error) {
	home, _ := os.UserHomeDir()
	root, err := claude.ResolveRoot(os.Getenv, home)
	if err != nil {
		return claude.Adapter{}, "", err
	}
	self, err := os.Executable()
	cwd, _ := os.Getwd()
	return claude.Adapter{Root: root, Version: claude.CommandVersion, Getenv: os.Getenv, Home: home, GOOS: runtime.GOOS, Cwd: cwd, ManagedDir: claude.ManagedDir(runtime.GOOS)}, self, err
}

func runOperation(cmd string, op func(install.Options) error, opts install.Options, stdout, stderr io.Writer) int {
	adapter, self, err := resolve()
	if err == nil {
		opts.Adapter, opts.BushiPath, opts.Out = adapter, self, stdout
		err = op(opts)
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi %s: %v\n", cmd, err)
		return 1
	}
	return 0
}
