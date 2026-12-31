package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/zones"
)

var (
	taskID          = regexp.MustCompile(`(?i)\bT\d+\b`)
	surfacesTitle   = `(?:allowed[ \t]+)?` + regexp.QuoteMeta(content.Sections.EditSurfaces) + `:?`
	surfacesHeading = regexp.MustCompile(`(?im)^(?:#+[ \t]+(?:\*\*)?` + surfacesTitle + `(?:\*\*)?|\*\*` + surfacesTitle + `\*\*:?|(?:allowed[ \t]+)?` + regexp.QuoteMeta(content.Sections.EditSurfaces) + `:)[ \t]*$`)
	sectionStart    = regexp.MustCompile(`(?m)^(?:#|\*\*).*$`)
	gitStateUse     = regexp.MustCompile(`(?i)\bgit\s+(?:worktree|checkout|switch|stash)\b|\bworktree\s+(?:add|remove|prune)\b`)
	scratchRemoval  = regexp.MustCompile(`(?i)\b(?:remove|delete|clean\s+up|rm\s+-\w*r\w*)\b[^.;\n]*?\b(?:scratch(?:\s+(?:dir\w*|paths?))?|temp(?:orary)?\s+dir\w*|worktrees?)\b`)
	negation        = regexp.MustCompile(`(?i)\b(?:never|not|don't|no)\b`)
	alternative     = regexp.MustCompile(`(?i)\b(?:without|instead\s+of|rather\s+than)\s+$`)
	worktreePlace   = regexp.MustCompile(`(?i)\b(?:from|in|inside|under)\s+(?:(?:the|this|that|its|your|their|a|an|each)\s+)?(?:[\w-]+\s+)?worktrees?$`)
	noteDash        = regexp.MustCompile(`^[-–—]+$`)
	parenthetical   = regexp.MustCompile(`\([^)]*\)`)
	fileName        = regexp.MustCompile(`^[\w*.-]*\w\.[A-Za-z][A-Za-z0-9]+$`)
	determiner      = regexp.MustCompile(`(?i)\b(?:the|this|that|its|your|their|a|an|each)\s+$`)
	placeFollows    = regexp.MustCompile(`(?i)^(?:\s*$|\s*[(,:]|\s+(?:[/~]|\.\.?/|(?:at|in|of|for|on|under|with|where)\b))`)
	clauseEnd       = regexp.MustCompile(`[.;\n]`)
	worktreeList    = regexp.MustCompile(`(?i)^git\s+worktree\s+list\b`)
)

// definitionRule is a rule of an agent's definition and the wording a prompt that breaks it can use instead.
type definitionRule struct{ rule, instead string }

// definitionRules holds, per linted agent, the definition rule a prompt breaks by asking for a git
// worktree, checkout, switch or stash, and the one it breaks by asking to remove scratch.
var definitionRules = map[string][2]definitionRule{
	"bushi-writer": {
		{"bushi-writer never changes git state, the parent owns git and the tree", "work on the branch and worktree already checked out; the parent runs git"},
		{"bushi-writer reports every scratch path it created and never deletes one; you remove them", "report every scratch path you created"},
	},
	"bushi-verifier": {
		{"bushi-verifier builds its copies with git archive and never uses git checkout, git stash or a git worktree command other than list", "build each copy with git archive <commit> | tar -x -C <a fresh mktemp -d directory>"},
		{"bushi-verifier reports every scratch directory it created and never deletes one; you remove them when the task closes", "list every scratch directory you created in your report"},
	},
}

// GuardAgent denies a bushi-writer or bushi-verifier launch whose prompt contradicts the agent's
// definition; for bushi-writer also one whose prompt does not name the branch's task document, a task ID
// or its edit surfaces, one whose last edit-surfaces section lists no path without saying none, or holds
// an entry covering every file ("." or "*") or an absolute path, and, from zone high on, one whose task document is older than the last source
// edit, and while the branch's plan waits for the user, as the edit gate refuses edits; for bushi-verifier
// also a recheck after verifierRechecks blocked verdicts in a row on the branch until the user answers, whether it
// launches a verifier or resumes one with a message (see guardResume), and a
// launch it lets run snapshots the other repositories its prompt names (see recordVerifierLaunch). A built-in
// agent's launch gets its configured model and effort (see fillOverride). Other agents pass.
// Each deny is also written to the zone log.
func GuardAgent(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	if input.Tool.To != "" {
		return guardResume(input)
	}
	agent := input.Tool.SubagentType
	if slices.Contains(config.BuiltinAgents, agent) {
		return fillOverride(input, agent), nil
	}
	if _, linted := definitionRules[agent]; !linted {
		return agents.Decision{}, nil
	}
	dir := input.StateDir
	var zone zones.Zone
	if dir != "" {
		zone, _ = zones.Current(dir, input.SessionID)
	}
	var problems []problem
	var planDirs []string
	if agent == "bushi-writer" {
		doc := gateDocument(input.Cwd)
		problems = problemsOf(ruleLaunchPrompt, promptProblems(input.Tool.Prompt, doc)...)
		if body, ok := surfacesSection(input.Tool.Prompt); ok {
			problems = append(problems, problemsOf(ruleLaunchSurfaces, surfacesProblems(body)...)...)
		}
		if doc != "" && zone.AtLeast(zones.High) && staleDocument(input.Cwd, doc) {
			problems = append(problems, problem{ruleLaunchStaleDocument, fmt.Sprintf("in context zone %s the task document %s must be newer than the last source edit: update the task document's ## Log", zone, doc)})
		}
		planDirs = launchPlanDirs(input.Cwd, input.Tool.Prompt)
		for _, d := range planDirs {
			settleOutside(input.Cwd, d)
			if p, err := planCheck(d, dir, input.SessionID, "launch", "pre-tool-use-agent"); err != nil {
				logGate("pre-tool-use-agent", err)
			} else if p.text != "" {
				problems = append(problems, p)
			}
		}
	}
	if agent == "bushi-verifier" && dir != "" {
		if p := recheckProblem(input.Cwd, input.SessionID, dir); p != "" {
			problems = append(problems, problem{ruleVerifierRecheckLimit, p})
		}
	}
	problems = append(problems, problemsOf(ruleLaunchContradiction, contradictions(agent, input.Tool.Prompt)...)...)
	problems, notices := byLevel(dir, problems)
	notePlanChange("pre-tool-use-agent", problems, notices, planDirs...)
	if len(problems) == 0 {
		if agent == "bushi-verifier" {
			recordVerifierLaunch(input)
		}
		return agents.Decision{Context: notify(input, "pre-tool-use-agent", notices)}, nil
	}
	reason := stamp("this %s launch was not run; fix each problem, then launch again:\n- %s", agent, joinProblems(problems, "\n- "))
	if dir != "" {
		_ = zones.LogDenial(dir, zones.Observation{Time: time.Now(), Session: input.SessionID, Zone: zone, Denied: reason})
	}
	return deny(input, "pre-tool-use-agent", rulesOf(problems), refusal(reason))
}

// guardResume refuses a message to a bushi-verifier that already gave a verdict in cwd's repository while
// recheckProblem holds its branch. Messages to any other agent pass.
func guardResume(input agents.Event) (agents.Decision, error) {
	file, ok := verifierFile(input.Cwd)
	if !ok || input.StateDir == "" || !slices.ContainsFunc(loadVerifier(file).Verdicts, func(v verdict) bool { return v.Agent == input.Tool.To }) {
		return agents.Decision{}, nil
	}
	p := recheckProblem(input.Cwd, input.SessionID, input.StateDir)
	if p == "" {
		return agents.Decision{}, nil
	}
	problems, notices := byLevel(input.StateDir, []problem{{ruleVerifierRecheckLimit, p}})
	if len(problems) == 0 {
		return agents.Decision{Context: notify(input, "pre-tool-use-agent", notices)}, nil
	}
	return deny(input, "pre-tool-use-agent", rulesOf(problems), refusal(stamp("this message to the bushi-verifier was not sent:\n- %s", joinProblems(problems, "\n- "))))
}

// fillOverride rewrites a built-in agent's launch to carry the configured model and effort the call does not
// name; a value the call names wins. It leaves the permission decision to the user's rules, and lets the call
// run unchanged when the config is unreadable or adds nothing, or the runtime sends no whole input to rewrite.
func fillOverride(input agents.Event, agent string) agents.Decision {
	if input.StateDir == "" || input.RawTool == nil {
		return agents.Decision{}
	}
	cfg, err := loadConfig(input.StateDir)
	if err != nil {
		return agents.Decision{}
	}
	o := cfg.Agents[agent]
	tool := input.RawTool
	changed := false
	for _, f := range [][2]string{{"model", o.Model}, {"effort", o.Effort}} {
		key, value := f[0], f[1]
		if v := string(tool[key]); value == "" || v != "" && v != "null" && v != `""` {
			continue
		}
		tool[key], _ = json.Marshal(value)
		changed = true
	}
	if !changed {
		return agents.Decision{}
	}
	return agents.Decision{UpdatedInput: tool}
}

// recheckProblem refuses a recheck while cwd's branch has verifierRechecks or more blocked verdicts
// since its last pass and the prompt the user last typed in the session is not newer than the last of them; that
// time keeps whole seconds, so a prompt in the verdict's own second waits for the next one.
func recheckProblem(cwd, session, dir string) string {
	file, ok := verifierFile(cwd)
	if !ok {
		return ""
	}
	branch, _ := gitOutput(cwd, "rev-parse", "--abbrev-ref", "HEAD")
	run := blockedRun(loadVerifier(file), branch)
	if len(run) < verifierRechecks {
		return ""
	}
	if lastTyped(dir, session).After(run[len(run)-1].At) {
		return ""
	}
	return fmt.Sprintf("the bushi-verifier blocked %d times in a row on %s since its last pass, so the open blockers go to the user: ask the user in one line how to go on, and recheck only after they answer", len(run), branch)
}

// promptProblems names the fix for each element a writer prompt lacks; without a task document, or for
// a writer whose edit surfaces are none (one that only runs suites), no document or task ID is needed.
func promptProblems(prompt, doc string) []string {
	var problems []string
	body, found := surfacesSection(prompt)
	if doc != "" && !(found && editsNothing(body)) {
		if ref := filepath.Join(taskdoc.Dir, filepath.Base(doc)); !strings.Contains(prompt, ref) {
			problems = append(problems, "name the task document "+ref+" (its absolute path in another worktree) and tell the writer to read it up to ## Log")
		}
		if !taskID.MatchString(prompt) {
			problems = append(problems, "name the task ID the writer works on, for example T2, with its spec IDs")
		}
	}
	if !found {
		problems = append(problems, "add a ## "+content.Sections.EditSurfaces+" section listing the paths the writer may change")
	}
	return problems
}

// contradictions names each clause of the prompt that asks the agent for what its definition forbids;
// a clause that negates the request before it ("never use git worktree") or puts without, instead of or rather
// than right before it restates the rule instead, "git worktree-free" names its absence, a removal whose
// worktree comes right after from, in, inside or under ("delete from the bushi worktree") names where it
// removes, and
// a git command after a determiner and before a path, preposition or the clause end ("work in the git
// worktree /path") names a place, not a request; "git worktree list" only reads.
func contradictions(agent, prompt string) []string {
	rules := definitionRules[agent]
	var problems []string
	for _, clause := range clauseEnd.Split(prompt, -1) {
		for i, re := range []*regexp.Regexp{gitStateUse, scratchRemoval} {
			for _, loc := range re.FindAllStringIndex(clause, -1) {
				before := clause[:loc[0]]
				match, after := clause[loc[0]:loc[1]], clause[loc[1]:]
				if negation.MatchString(before) || alternative.MatchString(before) || strings.HasPrefix(after, "-free") ||
					(re == scratchRemoval && worktreePlace.MatchString(match)) ||
					(re == gitStateUse && (worktreeList.MatchString(clause[loc[0]:]) || determiner.MatchString(before) && placeFollows.MatchString(after))) {
					continue
				}
				problems = append(problems, fmt.Sprintf("drop %q: %s; write instead: %q", clause[loc[0]:loc[1]], rules[i].rule, rules[i].instead))
			}
		}
	}
	return problems
}

// surfacesSection returns the body of the prompt's last edit-surfaces section, up to the next heading or
// bold line other than a bold none, and whether the prompt has one.
func surfacesSection(prompt string) (string, bool) {
	prompt = strings.ReplaceAll(prompt, "\r\n", "\n")
	headings := surfacesHeading.FindAllStringIndex(prompt, -1)
	if headings == nil {
		return "", false
	}
	body := prompt[headings[len(headings)-1][1]:]
	for _, next := range sectionStart.FindAllStringIndex(body, -1) {
		if !editsNothing(body[next[0]:next[1]]) {
			return body[:next[0]], true
		}
	}
	return body, true
}

// editsNothing reports whether an edit-surfaces section body says none, bare or as one list item.
func editsNothing(body string) bool {
	return strings.EqualFold(strings.Trim(listMarker.ReplaceAllString(strings.TrimSpace(body), ""), " \t\n`*."), "none")
}

// surfacesProblems names the fix for an edit-surfaces section body that lists no path without saying none,
// for each entry that covers every file in the repository (".", "*", "**/*") or is absolute, and for
// each line that the edit check would read wrong: prose before its path, or a second path on it.
func surfacesProblems(body string) []string {
	if editsNothing(body) {
		return nil
	}
	entries := surfaceEntries(body)
	if len(entries) == 0 {
		return []string{"the ## " + content.Sections.EditSurfaces + " section lists no path: list the repository-relative paths the writer may change, or write none for a writer that only runs suites"}
	}
	var problems []string
	for _, e := range entries {
		switch {
		case coversRepo(e):
			problems = append(problems, wholeRepoProblem(e))
		case filepath.IsAbs(e) || strings.HasPrefix(e, "~"):
			problems = append(problems, fmt.Sprintf("replace %q in ## %s with its repository-relative path; a path outside the repository needs no surface", e, content.Sections.EditSurfaces))
		}
	}
	for _, line := range misreadSurfaceLines(body) {
		problems = append(problems, fmt.Sprintf("rewrite %q in ## %s as one path or glob per line, notes in parentheses: the writer's edit check reads only the first word of each line", line, content.Sections.EditSurfaces))
	}
	return problems
}

func wholeRepoProblem(entry string) string {
	return fmt.Sprintf("drop %q from ## %s: it covers the whole repository; list exact repository-relative paths or narrow globs", entry, content.Sections.EditSurfaces)
}

// coversRepo reports whether an edit-surfaces entry covers every file in the repository: ".", "*", "**/*".
func coversRepo(e string) bool {
	c := path.Clean(e)
	return c == "." || strings.Trim(c, "*/") == ""
}

// misreadSurfaceLines returns the list items, marker removed, that name a path the edit check would not read:
// a path after a first word that is not one, or a second path after a first path not ending in a colon.
// Text in parentheses, after a dash or after "<path>:" is a note, and items led by code spans list every
// span. Lines without a list marker are prose that may follow the list without a heading, so they are not read.
func misreadSurfaceLines(body string) []string {
	var out []string
	for _, raw := range strings.Split(body, "\n") {
		item := strings.TrimSpace(raw)
		line := listMarker.ReplaceAllString(item, "")
		if line == item || leadingCodes.MatchString(line) {
			continue
		}
		fields := strings.Fields(parenthetical.ReplaceAllString(line, ""))
		if len(fields) < 2 {
			continue
		}
		leadsWithPath := strings.ContainsAny(surfaceWord(fields[0]), "/.*?[")
		if leadsWithPath && strings.HasSuffix(fields[0], ":") {
			continue
		}
		for _, f := range fields[1:] {
			if noteDash.MatchString(f) {
				break
			}
			if w := strings.Trim(f, ",;:.\"'`*"); strings.Contains(w, "/") || fileName.MatchString(w) {
				out = append(out, line)
				break
			}
		}
	}
	return out
}

// staleDocument reports whether the last source edit is newer than the task document. The last source
// edit is the newest modification time on disk among the files HEAD changed and the modified, staged and
// untracked files, outside .bushi/, in cwd's worktree, which may not be the one holding the document; a
// commit made after the Log update does not count as an edit.
func staleDocument(cwd, doc string) bool {
	info, err := os.Stat(doc)
	if err != nil {
		return false
	}
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return false
	}
	last, ok := lastSourceEdit(root)
	return ok && last.After(info.ModTime())
}

func lastSourceEdit(root string) (time.Time, bool) {
	changed, err := gitOutput(root, "ls-files", "-z", "--modified", "--others", "--exclude-standard")
	if err != nil {
		return time.Time{}, false
	}
	staged, _ := gitOutput(root, "diff", "--cached", "--name-only", "-z")
	committed, _ := gitOutput(root, "diff-tree", "--no-commit-id", "--name-only", "-r", "-z", "--root", "HEAD")
	var last time.Time
	for _, p := range strings.Split(changed+"\x00"+staged+"\x00"+committed, "\x00") {
		if p == "" || strings.HasPrefix(p, ".bushi/") {
			continue
		}
		if info, err := os.Stat(filepath.Join(root, p)); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last, true
}
