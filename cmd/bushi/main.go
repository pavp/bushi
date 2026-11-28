package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/install"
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
	case "hook":
		// Hooks fail open: an event this binary does not know, such as one retired after an upgrade, must never break a session.
		return 0
	default:
		fmt.Fprintf(stderr, "bushi: unknown command %q\n\n%s", args[0], usage)
		return 2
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

func runOperation(cmd string, op func(install.Options) error, opts install.Options, stdout, stderr io.Writer) int {
	home, _ := os.UserHomeDir()
	root, err := claude.ResolveRoot(os.Getenv, home)
	if err == nil {
		var self string
		if self, err = os.Executable(); err == nil {
			opts.Adapter, opts.BushiPath, opts.Out = claude.Adapter{Root: root, Version: claude.CommandVersion}, self, stdout
			err = op(opts)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi %s: %v\n", cmd, err)
		return 1
	}
	return 0
}
