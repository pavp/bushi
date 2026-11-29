package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/commitmsg"
	"github.com/pavp/bushi/internal/taskdoc"
)

// commitCall is one git commit a Bash command runs, with the directory cd and -C left it in.
type commitCall struct {
	dir string
	// all is -a: tracked changes are committed without being staged.
	all   bool
	paths []string
	// subject is the first -m line; known is false when the message comes from a file, an editor or a
	// command substitution the hook cannot evaluate.
	subject string
	known   bool
	// stagedIn holds the directories of git commands earlier in the same Bash command that change the
	// index; the hook runs before them, so the index it would read is stale.
	stagedIn []string
}

// PreToolUseBash denies a git commit that follows a staging command in the same Bash command, whose staged diff adds conflict markers, whose -m subject is not a
// Conventional Commit, or that lands on the default branch while a task document owns open work. It runs
// in every agent, subagents included, since a subagent's commit lands on the same branch.
func PreToolUseBash(in io.Reader, out io.Writer) error {
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	var problems []string
	for _, c := range commitCalls(input.ToolInput.Command, input.Cwd) {
		problems = append(problems, commitProblems(c)...)
	}
	if len(problems) == 0 {
		return nil
	}
	reason := stamp("this commit was not run; fix each problem, then commit again:\n- %s", strings.Join(problems, "\n- "))
	return json.NewEncoder(out).Encode(hookOutput{HookSpecificOutput: &hookSpecific{
		HookEventName: "PreToolUse", PermissionDecision: "deny", PermissionDecisionReason: limit(reason),
	}})
}

func commitProblems(c commitCall) []string {
	root, err := gitOutput(c.dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil
	}
	var problems []string
	if stagesFirst(root, c) {
		problems = append(problems, "the same Bash command changes the index before it commits, so this check cannot see what the commit would hold: run the git add (or other staging command) as its own Bash command, then run git commit alone")
	} else if markers := conflictMarkers(root, c); len(markers) > 0 {
		problems = append(problems, fmt.Sprintf("the commit adds conflict markers at %s: resolve the conflict, remove the markers and stage the files again", strings.Join(markers, ", ")))
	}
	if c.known && !commitmsg.Conventional(c.subject) {
		problems = append(problems, fmt.Sprintf("the subject %q is not a Conventional Commit: write it as type(scope): description, for example \"fix(hooks): keep the session id\"", c.subject))
	}
	if p := defaultBranchProblem(root); p != "" {
		problems = append(problems, p)
	}
	return problems
}

func stagesFirst(root string, c commitCall) bool {
	for _, dir := range c.stagedIn {
		if r, err := gitOutput(dir, "rev-parse", "--show-toplevel"); err == nil && r == root {
			return true
		}
	}
	return false
}

// conflictMarkers lists path:line for each added line that opens or closes a conflict; a bare =======
// is left alone, since it is also a Markdown heading underline.
func conflictMarkers(root string, c commitCall) []string {
	args := []string{"diff", "--cached"}
	if c.all || len(c.paths) > 0 {
		args = []string{"diff", "HEAD"}
	}
	args = append(args, "-U0", "--no-color", "--no-ext-diff", "--")
	diff, err := gitOutput(root, append(args, c.paths...)...)
	if err != nil {
		return nil
	}
	var found []string
	var path, prev string
	line := 0
	for _, l := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "+++ ") && strings.HasPrefix(prev, "--- "):
			path = strings.TrimPrefix(strings.TrimPrefix(l, "+++ "), "b/")
		case strings.HasPrefix(l, "@@ "):
			line = hunkStart(l)
		case strings.HasPrefix(l, "+"):
			if isMarker(l[1:]) {
				found = append(found, path+":"+strconv.Itoa(line))
			}
			line++
		}
		prev = l
	}
	return found
}

func isMarker(l string) bool {
	for _, m := range []string{"<<<<<<<", ">>>>>>>"} {
		if rest, ok := strings.CutPrefix(l, m); ok && (rest == "" || rest[0] == ' ') {
			return true
		}
	}
	return false
}

// hunkStart reads the new-file start line of a hunk header: @@ -a,b +c,d @@.
func hunkStart(header string) int {
	_, after, _ := strings.Cut(header, " +")
	n, _ := strconv.Atoi(strings.FieldsFunc(after, func(r rune) bool { return r == ',' || r == ' ' })[0])
	return n
}

func defaultBranchProblem(root string) string {
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	def := taskdoc.DefaultBranch(root)
	if err != nil || branch != def {
		return ""
	}
	paths, _ := filepath.Glob(filepath.Join(root, taskdoc.Dir, "*.md"))
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		owner := taskdoc.FrontmatterValue(src, "branch")
		if _, open := taskdoc.NextTask(src); open && owner != "" && owner != def {
			return fmt.Sprintf("the commit lands on the default branch %s while task document %s owns open work for branch %s: run git switch %s (or create that branch from here) and commit there", def, path, owner, owner)
		}
	}
	return ""
}

// commitCalls finds the git commit invocations of a Bash command, following cd and git -C. It reads the
// command as plain words: variables, globs and command substitutions stay unevaluated.
func commitCalls(command, cwd string) []commitCall {
	var calls []commitCall
	var staged []string
	dir := cwd
	for _, words := range shellSegments(command) {
		for len(words) > 0 && strings.Contains(words[0], "=") && !strings.HasPrefix(words[0], "-") {
			words = words[1:]
		}
		if len(words) == 0 {
			continue
		}
		switch words[0] {
		case "cd":
			if len(words) > 1 {
				dir = joinDir(dir, words[1])
			}
		case "git":
			if c, ok := parseCommit(words[1:], dir); ok {
				c.stagedIn = slices.Clone(staged)
				calls = append(calls, c)
			} else if sub, args, d := gitSubcommand(words[1:], dir); changesIndex(sub, args) {
				staged = append(staged, d)
			}
		}
	}
	return calls
}

func joinDir(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

// gitValueOptions are the global git options that take the next word as their value.
var gitValueOptions = map[string]bool{"-C": true, "-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true, "--config-env": true, "--exec-path": true}

// gitSubcommand skips git's global options, returning the subcommand, its arguments and the directory -C
// leaves it in.
func gitSubcommand(args []string, dir string) (string, []string, string) {
	i := 0
	for ; i < len(args) && strings.HasPrefix(args[i], "-"); i++ {
		if gitValueOptions[args[i]] && i+1 < len(args) {
			if args[i] == "-C" {
				dir = joinDir(dir, args[i+1])
			}
			i++
		}
	}
	if i >= len(args) {
		return "", nil, dir
	}
	return args[i], args[i+1:], dir
}

func changesIndex(sub string, args []string) bool {
	switch sub {
	case "add", "rm", "mv", "reset", "checkout", "switch", "merge", "cherry-pick", "revert", "pull", "rebase", "am":
		return true
	case "restore":
		return slices.Contains(args, "--staged") || slices.Contains(args, "-S")
	case "stash":
		return len(args) == 0 || slices.Contains([]string{"push", "save", "pop", "apply"}, args[0])
	case "apply":
		return slices.Contains(args, "--index") || slices.Contains(args, "--cached")
	}
	return false
}

func parseCommit(args []string, dir string) (commitCall, bool) {
	sub, rest, dir := gitSubcommand(args, dir)
	if sub != "commit" {
		return commitCall{}, false
	}
	c := commitCall{dir: dir}
	message, other := "", false
	setMessage := func(m string) {
		if message == "" {
			message, c.known = m, true
		}
	}
	for j := 0; j < len(rest); j++ {
		a := rest[j]
		next := func() string {
			if j+1 < len(rest) {
				j++
				return rest[j]
			}
			return ""
		}
		switch {
		case a == "--":
			c.paths = append(c.paths, rest[j+1:]...)
			j = len(rest)
		case a == "--all":
			c.all = true
		case a == "--message":
			setMessage(next())
		case strings.HasPrefix(a, "--message="):
			setMessage(strings.TrimPrefix(a, "--message="))
		case a == "--file" || a == "--reuse-message" || a == "--reedit-message" || a == "--fixup" || a == "--squash" || a == "--template":
			next()
			other = true
		case strings.HasPrefix(a, "--file=") || strings.HasPrefix(a, "--reuse-message=") || strings.HasPrefix(a, "--reedit-message=") || strings.HasPrefix(a, "--fixup=") || strings.HasPrefix(a, "--squash=") || strings.HasPrefix(a, "--template="):
			other = true
		case a == "--author" || a == "--date" || a == "--cleanup" || a == "--trailer" || a == "--pathspec-from-file":
			next()
		case strings.HasPrefix(a, "--"):
		case strings.HasPrefix(a, "-") && len(a) > 1:
			for k := 1; k < len(a); k++ {
				switch a[k] {
				case 'a':
					c.all = true
					continue
				case 'm':
					m := a[k+1:]
					if m == "" {
						m = next()
					}
					setMessage(m)
				case 'F', 'C', 'c', 't':
					if a[k+1:] == "" {
						next()
					}
					other = true
				default:
					continue
				}
				break
			}
		default:
			c.paths = append(c.paths, a)
		}
	}
	if other && message == "" {
		c.known = false
	}
	c.subject, c.known = subjectOf(message, c.known)
	return c, true
}

// subjectOf is the first line of an -m message; a heredoc message, $(cat <<'EOF' ... EOF), starts on the
// line after the heredoc opener, and any other substitution or variable leaves it unknown.
func subjectOf(message string, known bool) (string, bool) {
	if !known {
		return "", false
	}
	if strings.HasPrefix(message, "$(cat <<") {
		lines := strings.Split(message, "\n")
		if len(lines) < 2 {
			return "", false
		}
		return strings.TrimSpace(lines[1]), true
	}
	if strings.ContainsAny(message, "$`") {
		return "", false
	}
	subject, _, _ := strings.Cut(message, "\n")
	return strings.TrimSpace(subject), true
}

// shellSegments splits a command into the words of each simple command, honouring quotes and
// backslashes; ;, &, |, newlines and comments end a command, redirections and heredoc bodies are dropped.
func shellSegments(command string) [][]string {
	var segments [][]string
	var words []string
	var word strings.Builder
	inWord, dropNext := false, false
	type heredoc struct {
		delim string
		strip bool
	}
	var heredocs []heredoc
	endWord := func() {
		if inWord {
			if dropNext {
				dropNext = false
			} else {
				words = append(words, word.String())
			}
			word.Reset()
			inWord = false
		}
	}
	endSegment := func() {
		endWord()
		if len(words) > 0 {
			segments = append(segments, words)
			words = nil
		}
	}
	r := []rune(command)
	peek := func(i int) rune {
		if i < len(r) {
			return r[i]
		}
		return 0
	}
	for i := 0; i < len(r); i++ {
		switch ch := r[i]; {
		case ch == '\'':
			inWord = true
			for i++; i < len(r) && r[i] != '\''; i++ {
				word.WriteRune(r[i])
			}
		case ch == '"':
			inWord = true
			for i++; i < len(r) && r[i] != '"'; i++ {
				if r[i] == '\\' && i+1 < len(r) && strings.ContainsRune("\"\\$`", r[i+1]) {
					i++
				}
				word.WriteRune(r[i])
			}
		case ch == '\\':
			if i+1 < len(r) && r[i+1] != '\n' {
				inWord = true
				word.WriteRune(r[i+1])
			}
			i++
		case ch == '#' && !inWord:
			for i < len(r) && r[i] != '\n' {
				i++
			}
			i--
		case ch == '<' && peek(i+1) == '<' && peek(i+2) != '<':
			endWord()
			i += 2
			strip := peek(i) == '-'
			if strip {
				i++
			}
			for peek(i) == ' ' || peek(i) == '\t' {
				i++
			}
			var delim strings.Builder
			for ; i < len(r) && !strings.ContainsRune(" \t\n;&|<>()", r[i]); i++ {
				if r[i] != '\'' && r[i] != '"' && r[i] != '\\' {
					delim.WriteRune(r[i])
				}
			}
			i--
			heredocs = append(heredocs, heredoc{delim.String(), strip})
		case ch == '>' || ch == '<' || ch == '&' && peek(i+1) == '>':
			if inWord && strings.Trim(word.String(), "0123456789") == "" {
				word.Reset()
				inWord = false
			}
			endWord()
			for strings.ContainsRune("<>&|", peek(i+1)) {
				i++
			}
			dropNext = true
		case ch == '\n':
			endSegment()
			for _, h := range heredocs {
				for i+1 < len(r) {
					end := i + 1
					for end < len(r) && r[end] != '\n' {
						end++
					}
					line := string(r[i+1 : end])
					i = end
					if h.strip {
						line = strings.TrimLeft(line, "\t")
					}
					if line == h.delim {
						break
					}
				}
			}
			heredocs = nil
		case ch == ';' || ch == '&' || ch == '|' || ch == '(' || ch == ')':
			endSegment()
		case ch == ' ' || ch == '\t':
			endWord()
		default:
			inWord = true
			word.WriteRune(ch)
		}
	}
	endSegment()
	return segments
}
