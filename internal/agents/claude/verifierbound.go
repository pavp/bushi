package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/taskdoc"
)

const (
	verifierBound = 3
	verifiedKept  = 20
)

type verifierState struct {
	// Verified holds HEAD at the start of each bushi-verifier whose report ended in a passing verdict, newest last.
	// The key is not "verified": M13 wrote that one at every launch, whatever the verdict, so it must not carry over.
	Verified []string `json:"passed"`
	// Started holds HEAD when each bushi-verifier started, by agent ID, until SubagentStop reads its verdict.
	Started []startedVerifier `json:"started,omitempty"`
	// Blocked maps a branch to the boundary Stop last blocked at, so it blocks once per stretch of
	// unverified commits and a block in one worktree leaves the others alone.
	Blocked map[string]string `json:"blocked,omitempty"`
	// Uncredited says why the last passing verdict credited no commit, so the guards say how to fix it.
	Uncredited uncreditedReason `json:"uncredited,omitempty"`
}

// verifierFile lives in the common git directory, so every worktree of the repository shares it.
func verifierFile(dir string) (string, bool) {
	common, err := gitOutput(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return filepath.Join(common, "bushi", "verifier.json"), err == nil
}

func loadVerifier(file string) verifierState {
	var st verifierState
	if data, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(data, &st)
	}
	return st
}

func saveVerifier(file string, st verifierState) {
	data, err := json.Marshal(st)
	if err != nil || os.MkdirAll(filepath.Dir(file), 0o755) != nil {
		return
	}
	_, _ = atomicfile.Write(file, data, 0o644)
}

type startedVerifier struct {
	ID   string `json:"id"`
	Head string `json:"head"`
	// Heads holds the HEAD of every worktree of the repository when the verifier started.
	Heads []string `json:"heads,omitempty"`
}

// heads returns the start HEADs a verdict may credit; a start recorded before Heads existed has only Head.
func (s startedVerifier) heads() []string {
	if len(s.Heads) == 0 {
		return []string{s.Head}
	}
	return s.Heads
}

func recordVerifierStart(cwd, id string) {
	file, ok := verifierFile(cwd)
	head, err := gitOutput(cwd, "rev-parse", "HEAD")
	if !ok || err != nil || id == "" {
		return
	}
	st := loadVerifier(file)
	st.Started = lastN(append(st.Started, startedVerifier{id, head, worktreeHeads(cwd, head)}), verifiedKept)
	saveVerifier(file, st)
}

func worktreeHeads(cwd, head string) []string {
	heads := []string{head}
	out, err := gitOutput(cwd, "worktree", "list", "--porcelain")
	if err != nil {
		return heads
	}
	for _, line := range strings.Split(out, "\n") {
		if sha, ok := strings.CutPrefix(line, "HEAD "); ok && !slices.Contains(heads, sha) {
			heads = append(heads, sha)
		}
	}
	return heads
}

var (
	verdictLine  = regexp.MustCompile("(?im)^[ \t*_`]*verdict:[ \t*_`]*(pass|blocked)[ \t*_`.]*\r?$")
	verifiedLine = regexp.MustCompile("(?im)^[ \t*_`]*verified:[ \t*_`]*([0-9a-f]{7,40})[ \t*_`.]*\r?$")
)

// passed reports whether the last verdict line of a bushi-verifier report is a pass.
func passed(report string) bool {
	m := verdictLine.FindAllStringSubmatch(report, -1)
	return len(m) > 0 && strings.EqualFold(m[len(m)-1][1], "pass")
}

// recordVerdict closes the verifier's start and, only on a passing verdict, makes a commit it started on the
// newest verified one: the commit its last `Verified: <sha>` line names, which must be a worktree HEAD at the
// start; without that line, the start HEAD when every worktree sat on it. Without a start (it began before this
// hook was installed) nothing counts, since commits made while it ran would otherwise pass as verified.
func recordVerdict(cwd, id, report string) {
	file, ok := verifierFile(cwd)
	if !ok || id == "" {
		return
	}
	st := loadVerifier(file)
	var start *startedVerifier
	st.Started = slices.DeleteFunc(st.Started, func(s startedVerifier) bool {
		if s.ID == id {
			start = &s
			return true
		}
		return false
	})
	if start != nil && passed(report) {
		credited, why := "", uncreditedUnnamed
		if m := verifiedLine.FindAllStringSubmatch(report, -1); len(m) > 0 {
			why = uncreditedNotAtStart
			if sha, err := gitOutput(cwd, "rev-parse", "--verify", "--quiet", m[len(m)-1][1]+"^{commit}"); err == nil && slices.Contains(start.heads(), sha) {
				credited = sha
			}
		} else if len(start.heads()) == 1 {
			credited = start.Head
		}
		st.Uncredited = ""
		if credited == "" {
			st.Uncredited = why
		}
		if credited != "" {
			st.Verified = lastN(append(st.Verified, credited), verifiedKept)
		}
	}
	saveVerifier(file, st)
}

func lastN[T any](s []T, n int) []T {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

type riskCommit struct {
	short, subject string
	items          []int
}

// unverified returns the newest verified commit in HEAD's history, else the risk base, and the branch's
// own commits after it (see ownCommits) whose paths risk.Classify raises or whose Risk trailer
// declares an item, oldest first.
func unverified(root string, st verifierState, ref string) (string, []riskCommit) {
	boundary := ""
	for i := len(st.Verified) - 1; i >= 0 && boundary == ""; i-- {
		if _, err := gitOutput(root, "merge-base", "--is-ancestor", st.Verified[i], ref); err == nil {
			boundary = st.Verified[i]
		}
	}
	if boundary == "" && ref != "HEAD" {
		boundary, _ = gitOutput(root, "merge-base", ref, taskdoc.DefaultBranch(root))
	}
	if boundary == "" {
		boundary = risk.Base(root)
	}
	out, err := gitOutput(root, append([]string{"log", "--reverse", "--format=%x00%h%x09%s%x1f%B%x1e", "--name-only"}, ownCommits(root, boundary, ref)...)...)
	if err != nil {
		return boundary, nil
	}
	var commits []riskCommit
	for _, entry := range strings.Split(out, "\x00")[1:] {
		head, files, _ := strings.Cut(entry, "\x1e")
		head, message, _ := strings.Cut(head, "\x1f")
		short, subject, _ := strings.Cut(head, "\t")
		items := map[int]bool{}
		for _, f := range risk.Classify(strings.Fields(files)) {
			items[f.Item] = true
		}
		declared, _ := risk.Trailer(message)
		for _, item := range declared {
			items[item] = true
		}
		if len(items) > 0 {
			commits = append(commits, riskCommit{short, subject, slices.Sorted(maps.Keys(items))})
		}
	}
	return boundary, commits
}

// verifierReason asks for a bushi-verifier once the high-risk commits since the last passing verdict
// reach the bound, or at once when one names item 1 or 2, once per boundary. With background tasks pending it waits for a verifier started on
// HEAD, without spending the boundary's block, so a blocked verdict still asks at the next Stop.
func verifierReason(root string, background bool) string {
	file, ok := verifierFile(root)
	if !ok {
		return ""
	}
	st := loadVerifier(file)
	branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	boundary, commits := unverified(root, st, "HEAD")
	early := slices.ContainsFunc(commits, func(c riskCommit) bool {
		return slices.Contains(c.items, content.RiskData) || slices.Contains(c.items, content.RiskSecurity)
	})
	if len(commits) < verifierBound && !early || st.Blocked[branch] == boundary {
		return ""
	}
	if head, err := gitOutput(root, "rev-parse", "HEAD"); background && err == nil &&
		slices.ContainsFunc(st.Started, func(s startedVerifier) bool { return slices.Contains(s.heads(), head) }) {
		return ""
	}
	if st.Blocked == nil {
		st.Blocked = map[string]string{}
	}
	st.Blocked[branch] = boundary
	saveVerifier(file, st)
	if len(commits) < verifierBound {
		plural := map[bool]string{true: "s", false: ""}[len(commits) > 1]
		return stamp("%d high-risk work-unit commit%s since the last passing bushi-verifier verdict, and one naming item 1 or 2 is due at its slice's close; launch a bushi-verifier on them before finishing:\n%s%s", len(commits), plural, listCommits(commits, "- "), uncreditedHint(st))
	}
	return stamp("%d high-risk work-unit commits since the last passing bushi-verifier verdict; launch a bushi-verifier on them before finishing:\n%s%s", len(commits), listCommits(commits, "- "), uncreditedHint(st))
}

// unverifiedProblem names the fix for publishing ref while high-risk commits since the last passing verdict
// wait for one.
func unverifiedProblem(dir, ref string) string {
	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	file, ok := verifierFile(dir)
	if err != nil || !ok {
		return ""
	}
	st := loadVerifier(file)
	_, commits := unverified(root, st, ref)
	if len(commits) == 0 {
		return ""
	}
	plural := ""
	if len(commits) > 1 {
		plural = "s"
	}
	return fmt.Sprintf("%d high-risk work-unit commit%s since the last passing bushi-verifier verdict, unverified: launch a bushi-verifier on them and fix what it blocks, then publish again (a rebase or amend since the verifier started rewrites the commits it covered, so they count again):\n%s%s", len(commits), plural, listCommits(commits, "  - "), strings.TrimSuffix(uncreditedHint(st), "\n"))
}

type uncreditedReason string

const (
	uncreditedUnnamed    uncreditedReason = "unnamed"
	uncreditedNotAtStart uncreditedReason = "not-at-start"
)

func uncreditedHint(st verifierState) string {
	switch st.Uncredited {
	case uncreditedUnnamed:
		return "The last passing bushi-verifier credited no commit: its report must end with `Verified: <sha>` naming the HEAD it checked, as that HEAD stood when it started (worktrees sat at different commits, so Bushi cannot infer it). Launch it again naming the worktree path; never switch the user's checkout.\n"
	case uncreditedNotAtStart:
		return "The last passing bushi-verifier credited no commit: its `Verified: <sha>` line named a commit that was no worktree's HEAD when it started, such as one made while it ran. Launch it again on the current HEAD; never switch the user's checkout.\n"
	}
	return ""
}

func listCommits(commits []riskCommit, prefix string) string {
	var b strings.Builder
	for _, c := range commits {
		words := make([]string, len(c.items))
		for i, item := range c.items {
			words[i] = fmt.Sprint(item)
		}
		fmt.Fprintf(&b, "%s%s %s (item %s)\n", prefix, c.short, c.subject, strings.Join(words, ", "))
	}
	return b.String()
}

type subagentInput struct {
	Cwd                  string `json:"cwd"`
	AgentID              string `json:"agent_id"`
	AgentType            string `json:"agent_type"`
	LastAssistantMessage string `json:"last_assistant_message"`
}

func decodeVerifier(in io.Reader) (subagentInput, bool, error) {
	var input subagentInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return input, false, err
	}
	return input, input.AgentType == "bushi-verifier", nil
}

// SubagentStart records HEAD as a bushi-verifier starts, foreground or background; other agents pass. It
// never writes output.
func SubagentStart(in io.Reader, out io.Writer) error {
	input, ok, err := decodeVerifier(in)
	if ok {
		recordVerifierStart(input.Cwd, input.AgentID)
	}
	return err
}

// SubagentStop records a bushi-verifier's verdict once it finishes; PostToolUse cannot, because it fires
// at launch for a background agent. Other agents pass. It never writes output.
func SubagentStop(in io.Reader, out io.Writer) error {
	input, ok, err := decodeVerifier(in)
	if ok {
		recordVerdict(input.Cwd, input.AgentID, input.LastAssistantMessage)
	}
	return err
}
