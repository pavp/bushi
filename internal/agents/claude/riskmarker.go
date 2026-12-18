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
	dir = existingDir(dir)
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

// inExistingRepository reports whether the commit's declaration can be bound where the hook stands: its
// directory is no one an earlier git init, git clone or git worktree add of the command creates, and the
// nearest directory that exists, which is the directory itself unless the command makes it, lies inside a
// repository.
func (c commitCall) inExistingRepository() bool {
	for _, made := range c.created {
		if _, err := os.Stat(filepath.Join(made, ".git")); err == nil {
			continue
		}
		if rel, err := filepath.Rel(filepath.Clean(made), filepath.Clean(c.dir)); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return false
		}
	}
	_, err := gitOutput(existingDir(c.dir), "rev-parse", "--git-dir")
	return err == nil
}

// existingDir returns dir, or its nearest ancestor that exists when a command of the same line has yet to
// create it.
func existingDir(dir string) string {
	for {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

// createdDir returns the directory a git init, git clone or git worktree add with these arguments creates, run
// in dir; "" for any other subcommand.
func createdDir(sub string, args []string, dir string) string {
	switch sub {
	case "init":
		if p := positionals(args, "-b", "--initial-branch", "--template", "--separate-git-dir", "--object-format", "--ref-format"); len(p) > 0 {
			return joinDir(dir, p[0])
		}
		return dir
	case "clone":
		p := positionals(args, "-b", "--branch", "-o", "--origin", "--depth", "--template", "-c", "--config", "--reference", "--reference-if-able", "--separate-git-dir", "-j", "--jobs", "-u", "--upload-pack", "--filter", "--server-option", "--shallow-since", "--shallow-exclude", "--bundle-uri", "--revision", "--ref-format", "--object-format")
		switch {
		case len(p) > 1:
			return joinDir(dir, p[1])
		case len(p) == 1:
			name := strings.TrimSuffix(strings.TrimRight(p[0], "/"), ".git")
			name = name[strings.LastIndexAny(name, "/:")+1:]
			if name != "" {
				return joinDir(dir, name)
			}
		}
	case "worktree":
		if len(args) > 0 && args[0] == "add" {
			if p := positionals(args[1:], "-b", "-B", "--reason"); len(p) > 0 {
				return joinDir(dir, p[0])
			}
		}
	}
	return ""
}

// andStepsOnly reports whether command's steps are joined by && alone: no ;, ||, pipe, lone & or line
// break, even quoted, so a step runs only when every step before it succeeded.
func andStepsOnly(command string) bool {
	return !strings.ContainsAny(strings.ReplaceAll(command, "&&", ""), ";|&\n\r")
}

// positionals returns the words of args that are no option nor the value of one of valued, which take the
// next word as theirs.
func positionals(args []string, valued ...string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			return append(out, args[i+1:]...)
		case slices.Contains(valued, a):
			i++
		case strings.HasPrefix(a, "-") && a != "-":
		default:
			out = append(out, a)
		}
	}
	return out
}

// recordPending keeps what the hook let through for a command that runs commits, per worktree, until the
// command's post hook closes it: its echoed risk, or, when it echoed none, a mark that its commits are
// nobody else's. In a command of && steps alone, a commit in a repository the command creates is skipped: it
// runs only once that repository exists, so it never lands in the enclosing one, whose post hook would never
// close the entry; any other separator lets the commit run after a failed create step, in the enclosing one.
func recordPending(id, command string, calls []commitCall, items []int, marked bool) error {
	seen := map[string]bool{}
	chained := andStepsOnly(command)
	for _, c := range calls {
		if chained && !c.inExistingRepository() {
			continue
		}
		gitDir, err := gitOutput(existingDir(c.dir), "rev-parse", "--absolute-git-dir")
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
