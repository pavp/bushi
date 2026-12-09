package claude

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/risk"
)

var echoFlags = regexp.MustCompile(`^-[neE]+$`)

// riskMarkers reads the risk an agent echoes in a Bash command, echo "Risk: item N (reason)" or echo "Risk: none",
// before or after its commits: every marker applies to every commit of the command, so their items are unioned.
func riskMarkers(command, cwd string) (items []int, found bool, problems []problem) {
	for _, sc := range shellCommands(command, cwd) {
		words := sc.words
		// The parser leaves a compound command's keyword on the command it opens.
		for len(words) > 0 && slices.Contains([]string{"{", "if", "elif", "then", "while", "until", "do", "else", "!", "time", "builtin"}, words[0]) {
			words = words[1:]
		}
		if len(words) == 0 || path.Base(words[0]) != "echo" {
			continue
		}
		args := words[1:]
		for len(args) > 0 && echoFlags.MatchString(args[0]) {
			args = args[1:]
		}
		got, ok, err := risk.Marker(strings.Join(args, " "))
		if err != nil {
			problems = append(problems, problem{ruleCommitRiskTrailer, fmt.Sprintf("the risk marker cannot be read (%v); echo it as \"Risk: item N (reason)\" or \"Risk: none\", items 1 to 6, the reason in parentheses, without $ or backticks", err)})
			continue
		}
		if ok {
			found = true
			for _, i := range got {
				if !slices.Contains(items, i) {
					items = append(items, i)
				}
			}
		}
	}
	slices.Sort(items)
	return items, found, problems
}

// recordPending keeps the echoed risk of a command that runs commits, per worktree, until the commits land.
func recordPending(calls []commitCall, items []int) {
	commits := map[string]int{}
	var dirs []string
	for _, c := range calls {
		gitDir, err := gitOutput(c.dir, "rev-parse", "--absolute-git-dir")
		if err != nil {
			continue
		}
		if commits[gitDir] == 0 {
			dirs = append(dirs, gitDir)
		}
		commits[gitDir]++
	}
	for _, gitDir := range dirs {
		head, err := gitOutput(gitDir, "rev-parse", "--verify", "--quiet", "HEAD")
		if err != nil {
			head = unbornHead
		}
		_ = risk.AddPending(risk.PendingPath(gitDir), risk.Pending{Parent: head, Commits: commits[gitDir], Items: items})
	}
}
