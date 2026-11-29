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
}

func recordVerifierStart(cwd, id string) {
	file, ok := verifierFile(cwd)
	head, err := gitOutput(cwd, "rev-parse", "HEAD")
	if !ok || err != nil || id == "" {
		return
	}
	st := loadVerifier(file)
	st.Started = lastN(append(st.Started, startedVerifier{id, head}), verifiedKept)
	saveVerifier(file, st)
}

var verdictLine = regexp.MustCompile("(?im)^[ \t*_`]*verdict:[ \t*_`]*(pass|blocked)[ \t*_`.]*\r?$")

// passed reports whether the last verdict line of a bushi-verifier report is a pass.
func passed(report string) bool {
	m := verdictLine.FindAllStringSubmatch(report, -1)
	return len(m) > 0 && strings.EqualFold(m[len(m)-1][1], "pass")
}

// recordVerdict closes the verifier's start and, only on a passing verdict, makes the HEAD it started at
// the newest verified commit. Without a start (it began before this hook was installed) nothing counts,
// since commits made while it ran would otherwise pass as verified.
func recordVerdict(cwd, id, report string) {
	file, ok := verifierFile(cwd)
	if !ok || id == "" {
		return
	}
	st := loadVerifier(file)
	head := ""
	st.Started = slices.DeleteFunc(st.Started, func(s startedVerifier) bool {
		if s.ID == id {
			head = s.Head
			return true
		}
		return false
	})
	if head != "" && passed(report) {
		st.Verified = lastN(append(st.Verified, head), verifiedKept)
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
// own commits after it (first parent, no merges) whose paths risk.Classify raises or whose Risk trailer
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
	out, err := gitOutput(root, "log", "--first-parent", "--no-merges", "--reverse", "--format=%x00%h%x09%s%x1f%B%x1e", "--name-only", boundary+".."+ref)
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
// reach the bound, once per boundary. With background tasks pending it waits for a verifier started on
// HEAD, without spending the boundary's block, so a blocked verdict still asks at the next Stop.
func verifierReason(root string, background bool) string {
	file, ok := verifierFile(root)
	if !ok {
		return ""
	}
	st := loadVerifier(file)
	branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	boundary, commits := unverified(root, st, "HEAD")
	if len(commits) < verifierBound || st.Blocked[branch] == boundary {
		return ""
	}
	if head, err := gitOutput(root, "rev-parse", "HEAD"); background && err == nil &&
		slices.ContainsFunc(st.Started, func(s startedVerifier) bool { return s.Head == head }) {
		return ""
	}
	if st.Blocked == nil {
		st.Blocked = map[string]string{}
	}
	st.Blocked[branch] = boundary
	saveVerifier(file, st)
	return stamp("%d high-risk work-unit commits since the last passing bushi-verifier verdict; launch a bushi-verifier on them before finishing:\n%s", len(commits), listCommits(commits, "- "))
}

// unverifiedProblem names the fix for publishing ref while high-risk commits since the last passing verdict
// wait for one.
func unverifiedProblem(dir, ref string) string {
	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	file, ok := verifierFile(dir)
	if err != nil || !ok {
		return ""
	}
	_, commits := unverified(root, loadVerifier(file), ref)
	if len(commits) == 0 {
		return ""
	}
	plural := ""
	if len(commits) > 1 {
		plural = "s"
	}
	return fmt.Sprintf("%d high-risk work-unit commit%s since the last passing bushi-verifier verdict, unverified: launch a bushi-verifier on them and fix what it blocks, then publish again (a rebase or amend since the verifier started rewrites the commits it covered, so they count again):\n%s", len(commits), plural, strings.TrimSuffix(listCommits(commits, "  - "), "\n"))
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
