package size

import (
	"strings"
	"testing"
)

func TestAStartOutsideHEADsHistoryIsNotMeasuredAndIsSaidOnce(t *testing.T) {
	dir, git := repo(t)
	git("switch", "-q", "-c", "feat/x")
	writeFile(t, dir, "a.txt", lines(300))
	git("add", "-A")
	git("commit", "-q", "-m", "plan work")
	start := git("rev-parse", "--short", "HEAD")
	started := []byte(strings.Replace(string(doc("5", "1 a T1 "+start)), "BASE", start, 1))
	git("switch", "-q", "-c", "fix/other", "main")
	writeFile(t, dir, "b.txt", lines(7))
	git("add", "-A")
	if _, n, err := Slice(dir, started, "fix/other", &Next{}); err == nil || n != 0 {
		t.Errorf("the next commit measured %d, %v; want no measure", n, err)
	}
	if n, err := Measure(dir, start); err == nil || n != 0 {
		t.Errorf("the task status measured %d, %v; want no measure", n, err)
	}
	git("commit", "-q", "-m", "other work")
	r, ok, err := Observe(dir, started, "fix/other")
	if err != nil || !ok || !r.Outside || r.Start != start || r.Lines != 0 {
		t.Errorf("first observation = %+v, %v, %v; want the start outside the branch, unmeasured", r, ok, err)
	}
	writeFile(t, dir, "c.txt", lines(7))
	git("add", "-A")
	git("commit", "-q", "-m", "more")
	if r, ok, err := Observe(dir, started, "fix/other"); err != nil || ok {
		t.Errorf("said again: %+v, %v, %v", r, ok, err)
	}
	git("switch", "-q", "feat/x")
	writeFile(t, dir, "d.txt", lines(3))
	git("add", "-A")
	git("commit", "-q", "-m", "slice work")
	if _, n, err := Slice(dir, started, "feat/x", nil); err != nil || n != 3 {
		t.Errorf("the plan's own branch measured %d, %v; want 3", n, err)
	}
}
