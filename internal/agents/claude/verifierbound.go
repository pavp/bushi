package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/risk"
)

const (
	verifierBound = 3
	verifiedKept  = 20
)

type verifierState struct {
	// Verified holds HEAD at each bushi-verifier launch, newest last.
	Verified []string `json:"verified"`
	// Started holds HEAD when each bushi-verifier call started, until PostToolUse reports that it ran.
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

// recordVerifierRan moves the call's start to the launches; without one (an older bushi started it) the
// current HEAD stands in.
func recordVerifierRan(cwd, id string) {
	file, ok := verifierFile(cwd)
	if !ok {
		return
	}
	st := loadVerifier(file)
	head := ""
	st.Started = slices.DeleteFunc(st.Started, func(s startedVerifier) bool {
		if s.ID == id && id != "" {
			head = s.Head
			return true
		}
		return false
	})
	if head == "" {
		h, err := gitOutput(cwd, "rev-parse", "HEAD")
		if err != nil {
			return
		}
		head = h
	}
	st.Verified = lastN(append(st.Verified, head), verifiedKept)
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

// unverified returns the newest verifier launch in HEAD's history, else the risk base, and the branch's
// own commits after it (first parent, no merges) whose paths risk.Classify raises or whose Risk trailer
// declares an item, oldest first.
func unverified(root string, st verifierState) (string, []riskCommit) {
	boundary := ""
	for i := len(st.Verified) - 1; i >= 0 && boundary == ""; i-- {
		if _, err := gitOutput(root, "merge-base", "--is-ancestor", st.Verified[i], "HEAD"); err == nil {
			boundary = st.Verified[i]
		}
	}
	if boundary == "" {
		boundary = risk.Base(root)
	}
	out, err := gitOutput(root, "log", "--first-parent", "--no-merges", "--reverse", "--format=%x00%h%x09%s%x1f%B%x1e", "--name-only", boundary+"..HEAD")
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

// verifierReason asks for a bushi-verifier once the high-risk commits since the last launch reach the
// bound, once per boundary.
func verifierReason(root string) string {
	file, ok := verifierFile(root)
	if !ok {
		return ""
	}
	st := loadVerifier(file)
	branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	boundary, commits := unverified(root, st)
	if len(commits) < verifierBound || st.Blocked[branch] == boundary {
		return ""
	}
	if st.Blocked == nil {
		st.Blocked = map[string]string{}
	}
	st.Blocked[branch] = boundary
	saveVerifier(file, st)
	return stamp("%d high-risk work-unit commits since the last bushi-verifier launch; launch a bushi-verifier on them before finishing:\n%s", len(commits), listCommits(commits, "- "))
}

// unverifiedProblem names the fix for publishing while high-risk commits since the last verifier launch
// wait for one.
func unverifiedProblem(dir string) string {
	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	file, ok := verifierFile(dir)
	if err != nil || !ok {
		return ""
	}
	_, commits := unverified(root, loadVerifier(file))
	if len(commits) == 0 {
		return ""
	}
	plural := ""
	if len(commits) > 1 {
		plural = "s"
	}
	return fmt.Sprintf("%d high-risk work-unit commit%s since the last bushi-verifier launch, unverified: launch a bushi-verifier on them, then publish again (a rebase or amend since the launch rewrites the commits it covered, so they count again):\n%s", len(commits), plural, strings.TrimSuffix(listCommits(commits, "  - "), "\n"))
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

// PostToolUseAgent records a bushi-verifier call that ran, with HEAD from when it started, as the newest
// verifier launch; other agents pass. It never writes output.
func PostToolUseAgent(in io.Reader, out io.Writer) error {
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	if input.ToolInput.SubagentType == "bushi-verifier" {
		recordVerifierRan(input.Cwd, input.ToolUseID)
	}
	return nil
}
