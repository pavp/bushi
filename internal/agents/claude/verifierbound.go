package claude

import (
	"encoding/json"
	"fmt"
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

func recordVerifierLaunch(cwd string) {
	file, ok := verifierFile(cwd)
	head, err := gitOutput(cwd, "rev-parse", "HEAD")
	if !ok || err != nil {
		return
	}
	st := loadVerifier(file)
	st.Verified = append(st.Verified, head)
	if len(st.Verified) > verifiedKept {
		st.Verified = st.Verified[len(st.Verified)-verifiedKept:]
	}
	saveVerifier(file, st)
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
	var b strings.Builder
	b.WriteString(stamp("%d high-risk work-unit commits since the last bushi-verifier launch; launch a bushi-verifier on them before finishing:\n", len(commits)))
	for _, c := range commits {
		words := make([]string, len(c.items))
		for i, item := range c.items {
			words[i] = fmt.Sprint(item)
		}
		fmt.Fprintf(&b, "- %s %s (item %s)\n", c.short, c.subject, strings.Join(words, ", "))
	}
	return b.String()
}
