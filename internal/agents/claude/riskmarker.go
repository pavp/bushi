package claude

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/risk"
)

var (
	echoFlags = regexp.MustCompile(`^-[neE]+$`)
	printer   = regexp.MustCompile(`\b(?:echo|printf)\b`)
	riskLabel = regexp.MustCompile(`(?i)\brisk[ \t]*:`)
)

const unreadMarker = `the command prints a Risk line with echo or printf that the hook cannot read as a risk marker; declare it with one plain echo of literal text, "Risk: item N (reason)" or "Risk: none", in the same command`

// riskMarkers reads the risk an agent echoes in a Bash command, echo "Risk: item N (reason)" or echo "Risk: none",
// before or after its commits: every marker applies to every commit of the command, so their items are unioned.
func riskMarkers(command, cwd string) (items []int, found bool, problems []problem) {
	for _, sc := range shellCommands(command, cwd) {
		words := sc.words
		// The parser leaves a compound command's keyword on the command it opens.
		words = withoutKeywords(words)
		if len(words) == 0 || !riskLabel.MatchString(strings.Join(words, " ")) {
			continue
		}
		// Only echo is read; a Risk line printf prints, or an echo the hook cannot read, is refused so no
		// declared item is lost. Risk text in any other command (grep, gh, sed) is not a marker.
		switch path.Base(words[0]) {
		case "printf":
			problems = addProblem(problems, unreadMarker)
			continue
		case "echo":
		default:
			// A wrapper the hook does not strip (sudo, eval, nice, xargs, exec) still lets echo or printf print the
			// line, so it is refused rather than dropped.
			if printsRisk(words) {
				problems = addProblem(problems, unreadMarker)
			}
			continue
		}
		args := words[1:]
		for len(args) > 0 && echoFlags.MatchString(args[0]) {
			args = args[1:]
		}
		got, ok, err := risk.Marker(strings.Join(args, " "))
		if err != nil {
			problems = addProblem(problems, fmt.Sprintf("the risk marker cannot be read (%v); echo it as \"Risk: item N (reason)\" or \"Risk: none\", items 1 to 6, the reason in parentheses, without $ or backticks", err))
			continue
		}
		if !ok {
			problems = addProblem(problems, unreadMarker)
			continue
		}
		found = true
		for _, i := range got {
			if !slices.Contains(items, i) {
				items = append(items, i)
			}
		}
	}
	slices.Sort(items)
	return items, found, problems
}

// compoundKeywords are the words the parser leaves on the command a compound command or a prefix opens.
var compoundKeywords = []string{"{", "if", "elif", "then", "while", "until", "do", "else", "!", "time", "-p", "nohup", "builtin"}

func withoutKeywords(words []string) []string {
	for len(words) > 0 && slices.Contains(compoundKeywords, words[0]) {
		words = words[1:]
	}
	return words
}

// printsRisk reports whether a command hands echo or printf a Risk line through a wrapper: a later word names
// echo or printf, or eval runs a string that does, with the label after it.
func printsRisk(words []string) bool {
	for i, w := range words[1:] {
		if words[0] == "eval" && printer.MatchString(w) && riskLabel.MatchString(w) {
			return true
		}
		if b := path.Base(w); (b == "echo" || b == "printf") && riskLabel.MatchString(strings.Join(words[i+2:], " ")) {
			return true
		}
	}
	return false
}

// addProblem adds a marker problem once, however many commands raise it.
func addProblem(problems []problem, text string) []problem {
	if slices.ContainsFunc(problems, func(p problem) bool { return p.text == text }) {
		return problems
	}
	return append(problems, problem{ruleCommitRiskTrailer, text})
}

// reflogDisabled reports whether dir's worktree keeps no HEAD reflog, which binds its commits' declarations to
// nothing: git does not create logs/HEAD when core.logAllRefUpdates is false, but it appends to one that exists.
func reflogDisabled(dir string) bool {
	v, err := gitOutput(dir, "config", "--type=bool", "--get", "core.logAllRefUpdates")
	if err != nil || v != "false" {
		return false
	}
	gitDir, err := gitOutput(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(gitDir, "logs", "HEAD"))
	return errors.Is(err, fs.ErrNotExist)
}

// inRepository reports whether dir is inside a git repository now.
func inRepository(dir string) bool {
	_, err := gitOutput(dir, "rev-parse", "--git-dir")
	return err == nil
}

// recordPending keeps what the hook let through for a command that runs commits, per worktree, until the
// command's post hook closes it: its echoed risk, or, when it echoed none, a mark that its commits are
// nobody else's.
func recordPending(id string, calls []commitCall, items []int, marked bool) error {
	seen := map[string]bool{}
	for _, c := range calls {
		gitDir, err := gitOutput(c.dir, "rev-parse", "--absolute-git-dir")
		if err != nil || seen[gitDir] {
			continue
		}
		seen[gitDir] = true
		entries := headReflog(gitDir)
		p := risk.Pending{ID: id, Since: len(entries), SinceAnchor: anchorAt(entries, len(entries)), Items: items, Undeclared: !marked}
		if err := risk.AddPending(risk.PendingPath(gitDir), p); err != nil {
			return err
		}
	}
	return nil
}
