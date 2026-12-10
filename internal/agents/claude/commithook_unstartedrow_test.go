package claude

import (
	"strings"
	"testing"
)

func TestTheCommitHookAppliesARowBudgetBeforeItsStartShaIsWritten(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	base := shortRef(t, repo, "main")
	doc := strings.NewReplacer("base-commit: b850a76", "base-commit: "+base, "budget: 400", "budget: 5", "slices:\n", "slices:\n  - 1 demo T1 budget=10\n").Replace(hookDoc)
	putDoc(t, repo, "demo", doc)
	stage(t, repo, "a.txt", "1\n2\n3\n4\n5\n6\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); got != "" {
		t.Errorf("6 lines against the unstarted row's budget of 10: %q", got)
	}
	stage(t, repo, "b.txt", "1\n2\n3\n4\n5\n")
	got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, "")
	for _, want := range []string{"11 changed lines", "since " + base, "budget of 10"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason lacks %q: %q", want, got)
		}
	}
}
