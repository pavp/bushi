package claude

import (
	"strings"
	"testing"
)

// Dropped tasks are closed: only [-] lets a commit onto the default branch; [ ] and [?] still own open work.
func TestACommitOnTheDefaultBranchIgnoresOnlyDroppedTasks(t *testing.T) {
	const task = "- [ ] T1 S1 demo: do it. Route: inline."
	for _, c := range []struct {
		name, tasks, log string
		refused          bool
	}{
		{"open", task, "", true},
		{"parked", "- [?] T1 S1 demo: do it. Route: inline.", "", true},
		{"unknown mark", "- [~] T1 S1 demo: do it. Route: inline.", "", true},
		{"dropped and open", "- [-] T1 S1 demo: do it. Route: inline.\n- [ ] T2 S1 more: do it. Route: inline.", "- L9 2026-12-07 decision [T1]: dropped\n", true},
		{"dropped and parked", "- [-] T1 S1 demo: do it. Route: inline.\n- [?] T2 S1 more: do it. Route: inline.", "- L9 2026-12-07 decision [T1]: dropped\n", true},
		{"dropped", "- [-] T1 S1 demo: do it. Route: inline.", "- L9 2026-12-07 decision [T1]: dropped, the user said so\n", false},
	} {
		repo := repoOnBranch(t, "feat/demo")
		doc := strings.Replace(hookDoc, task, c.tasks, 1)
		putDoc(t, repo, "demo", strings.TrimRight(doc, "\n")+"\n"+c.log)
		gitIn(t, repo, "switch", "-q", "main")
		stage(t, repo, "a.txt", "a\n")
		got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, "")
		if refused := strings.Contains(got, "default branch"); refused != c.refused {
			t.Errorf("%s: refused = %v, want %v: %q", c.name, refused, c.refused, got)
		}
	}
}

func TestAPlanWithDroppedTasksIsFinishedOnlyWhenNothingIsOpen(t *testing.T) {
	for _, c := range []struct {
		tasks string
		want  bool
	}{
		{"- [-] T1 S1 a: a. Route: inline.\n", true},
		{"- [-] T1 S1 a: a. Route: inline.\n- [x] T2 S1 b: b. Route: inline. Commit abc1234.\n", true},
		{"- [-] T1 S1 a: a. Route: inline.\n- [?] T2 S1 b: b. Route: inline.\n", false},
		{"- [-] T1 S1 a: a. Route: inline.\n- [ ] T2 S1 b: b. Route: inline.\n", false},
	} {
		if got := finished([]byte(c.tasks)); got != c.want {
			t.Errorf("finished(%q) = %v, want %v", c.tasks, got, c.want)
		}
	}
}
