package claude

import (
	"strings"
	"testing"
)

// budgetDoc puts a demo document with the given budget, delivery and slice rows into repo.
func budgetDoc(t *testing.T, repo, budget, delivery, rows string) {
	t.Helper()
	doc := strings.NewReplacer("base-commit: b850a76", "base-commit: "+shortRef(t, repo, "main"), "budget: 400", "budget: "+budget, "delivery:", "delivery: "+delivery, "slices:\n", "slices:\n"+rows).Replace(hookDoc)
	putDoc(t, repo, "demo", doc)
}

func commitRefusal(t *testing.T, repo string) string {
	t.Helper()
	return runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, "")
}

func wantBudgetRefusal(t *testing.T, name, got, budget string) {
	t.Helper()
	if !strings.Contains(got, "6 changed lines") || !strings.Contains(got, "budget of "+budget) {
		t.Errorf("%s: want 6 changed lines over a budget of %s, got %q", name, budget, got)
	}
}

func TestARowBudgetAppliesOnlyToItsOwnSlice(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	m := shortRef(t, repo, "main")
	stage(t, repo, "x.txt", "1\n2\n3\n4\n5\n6\n7\n8\n9\n")
	gitIn(t, repo, "commit", "-q", "-m", "s1")
	c1 := shortRef(t, repo, "HEAD")
	stage(t, repo, "a.txt", "1\n2\n3\n4\n5\n6\n")

	budgetDoc(t, repo, "5", "", "  - 1 a T1 "+m+" budget=exception\n  - 2 b T1 "+c1+"\n")
	wantBudgetRefusal(t, "slice 2 without a budget after slice 1's exception", commitRefusal(t, repo), "5")

	budgetDoc(t, repo, "5", "", "  - 1 a T1 "+m+"\n  - 2 b T1 "+c1+" budget=exception\n")
	if got := commitRefusal(t, repo); got != "" {
		t.Errorf("slice 2 under its budget=exception: %q", got)
	}

	budgetDoc(t, repo, "5", "", "  - 1 a T1 "+m+"\n  - 2 b T1 "+c1+" budget=3\n")
	wantBudgetRefusal(t, "slice 2 with budget=3", commitRefusal(t, repo), "3")

	budgetDoc(t, repo, "exception", "", "  - 1 a T1 "+m+"\n  - 2 b T1 "+c1+" budget=3\n")
	wantBudgetRefusal(t, "a row budget=3 under the document's exception", commitRefusal(t, repo), "3")
}

func TestARowBudgetNeverReachesAnotherSliceBranch(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	m := shortRef(t, repo, "main")
	gitIn(t, repo, "switch", "-q", "-c", "feat/demo-1-a")
	budgetDoc(t, repo, "5", "stacked", "  - 1 a T1 "+m+"\n  - 2 b T1 budget=exception\n")
	stage(t, repo, "a.txt", "1\n2\n3\n4\n5\n6\n")
	wantBudgetRefusal(t, "slice 1's branch with slice 2's exception", commitRefusal(t, repo), "5")

	gitIn(t, repo, "commit", "-q", "-m", "s1")
	gitIn(t, repo, "switch", "-q", "-c", "feat/demo-2-b")
	stage(t, repo, "b.txt", "1\n2\n3\n4\n5\n6\n")
	budgetDoc(t, repo, "5", "stacked", "  - 1 a T1 "+m+" budget=exception\n  - 2 b T1\n")
	wantBudgetRefusal(t, "slice 2's branch with slice 1's exception", commitRefusal(t, repo), "5")
}

func TestTheChainTrackerUsesTheDocumentBudget(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	m := shortRef(t, repo, "main")
	stage(t, repo, "a.txt", "1\n2\n3\n4\n5\n6\n")
	budgetDoc(t, repo, "5", "chain", "  - 1 a T1 "+m+" budget=exception\n")
	wantBudgetRefusal(t, "the tracker with a row exception", commitRefusal(t, repo), "5")

	budgetDoc(t, repo, "exception", "chain", "  - 1 a T1 "+m+" budget=3\n")
	if got := commitRefusal(t, repo); got != "" {
		t.Errorf("the tracker under the document's exception with a row budget=3: %q", got)
	}
}

func TestARowBudgetNeverChangesTheFingerprints(t *testing.T) {
	d := func(budget string) []byte {
		return []byte("---\ntask: x\nbudget: 400\nslices:\n  - 1 a T1 aaaaaaa" + budget + "\n  - 2 b T2\n---\n\n## Tasks\n\n- [ ] T1 S1 a: a. Route: inline.\n- [ ] T2 S1 b: b. Route: inline.\n")
	}
	plan, core := planFingerprint(d("")), coreFingerprint(d(""))
	for _, b := range []string{" budget=600", " budget=exception"} {
		if planFingerprint(d(b)) != plan || coreFingerprint(d(b)) != core {
			t.Errorf("row%q changed a fingerprint", b)
		}
	}
}
