package claude

import (
	"strings"
	"testing"
)

// Dropped tasks are closed: a document whose remaining tasks are all [-] no longer owns open work.
func TestACommitOnTheDefaultBranchIgnoresDroppedTasks(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", strings.ReplaceAll(hookDoc, "- [ ] ", "- [-] "))
	gitIn(t, repo, "switch", "-q", "main")
	stage(t, repo, "a.txt", "a\n")
	if got := runPreToolUseBash(t, repo, `git commit -m "feat: a" -m "Risk: none"`, ""); strings.Contains(got, "default branch") {
		t.Errorf("commit on main refused for dropped tasks: %q", got)
	}
	putDoc(t, repo, "demo", hookDoc)
	if got := runPreToolUseBash(t, repo, `git commit -m "feat: a" -m "Risk: none"`, ""); !strings.Contains(got, "default branch") {
		t.Errorf("commit on main allowed with open tasks: %q", got)
	}
}
