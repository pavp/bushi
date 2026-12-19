package status

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
)

func TestWrite(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "base")
	base := git("rev-parse", "--short", "HEAD")
	git("switch", "-q", "-c", "feat/x-2-b")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("1\n2\n3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "a.go")
	git("commit", "-q", "-m", "a")
	src := []byte("---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: " + base + "\nbudget: 400\nslices:\n  - 1 a T1 " + base + "\n  - 2 b T2 " + base + "\n  - 3 c T3\n---\n\n## Tasks\n\n" +
		"- [x] T1 S1 a: done. Route: inline. Commit " + base + ".\n- [ ] T2 S1 b: next. Route: inline.\n- [ ] T3 S1 c: later. Route: inline.\n")
	var out bytes.Buffer
	Write(&out, Input{Repo: dir, Path: "x.md", Branch: "feat/x-2-b", Src: src, Result: taskdoc.Result{Warnings: []taskdoc.Finding{{Line: 1, Text: "w"}}}})
	want := "x.md (branch feat/x-2-b)\n" +
		"tasks: 1 of 3 done; next: T2 b (slice 2 b)\n" +
		"slice: 2 b since " + base + ": 3 of 400 committed changed lines\n" +
		"backup: missing\n" +
		"check: ok, 1 warning (run bushi task check)\n"
	if out.String() != want {
		t.Errorf("status =\n%s\nwant\n%s", out.String(), want)
	}

	out.Reset()
	exception := bytes.Replace(src, []byte("budget: 400"), []byte("budget: exception"), 1)
	Write(&out, Input{Repo: dir, Path: "x.md", Branch: "feat/x", Src: exception, Result: taskdoc.Result{Errors: []taskdoc.Finding{{}, {}}}})
	for _, w := range []string{"slice: 2 b since " + base + ": 3 committed changed lines (budget: exception)", "check: 2 errors (run bushi task check)"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("status lacks %q:\n%s", w, out.String())
		}
	}
}

func TestNextFollowsTheSliceOrder(t *testing.T) {
	src := []byte("---\ntask: x\nbranch: feat/x\nbase-commit:\nbudget: 400\nslices:\n  - 1 a T1\n  - 2 c T3,T2\n---\n\n## Tasks\n\n" +
		"- [x] T1 S1 a: done. Route: inline.\n- [ ] T2 S1 b: later. Route: inline.\n- [ ] T3 S1 c: next. Route: inline.\n- [ ] T4 S1 d: unsliced. Route: inline.\n")
	var out bytes.Buffer
	Write(&out, Input{Repo: t.TempDir(), Path: "x.md", Branch: "feat/x", Src: src})
	if !strings.Contains(out.String(), "tasks: 1 of 4 done; next: T3 c (slice 2 c)\n") {
		t.Errorf("status:\n%s", out.String())
	}
	done := []byte(strings.NewReplacer("- [ ] T2", "- [x] T2", "- [ ] T3", "- [x] T3").Replace(string(src)))
	out.Reset()
	Write(&out, Input{Repo: t.TempDir(), Path: "x.md", Branch: "feat/x", Src: done})
	if !strings.Contains(out.String(), "tasks: 3 of 4 done; next: T4 d\n") {
		t.Errorf("after the sliced tasks:\n%s", out.String())
	}
}

func TestWriteWithoutSlicesOrOpenTasks(t *testing.T) {
	src := []byte("---\ntask: x\nbranch: feat/x\nbase-commit:\nbudget: 400\nslices:\n---\n\n## Tasks\n\n- [x] T1 S1 a: done. Route: inline. Commit abcdef1.\n")
	var out bytes.Buffer
	Write(&out, Input{Repo: t.TempDir(), Path: "x.md", Branch: "feat/x", Src: src})
	for _, w := range []string{"tasks: 1 of 1 done\n", "slice: none started\n", "check: ok\n"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("status lacks %q:\n%s", w, out.String())
		}
	}
}

func TestWriteNamesTheSubstacks(t *testing.T) {
	doc := func(substacks, rows string) []byte {
		return []byte("---\ntask: x\nbranch: feat/x\nbase-commit:\nbudget: 400\nsubstacks: " + substacks + "\nslices:\n" + rows + "---\n\n## Tasks\n\n- [ ] T1 S1 a: next. Route: inline.\n")
	}
	rows := "  - 1 a T1\n  - 2 b T1\n  - 3 c T1\n  - 4 d T1\n  - 5 e T1\n  - 6 f T1\n"
	for _, c := range []struct{ substacks, want string }{
		{"2,4", "substacks: 1-2, 3-4, 5-6\n"},
		{"none", "substacks: one landing\n"},
	} {
		var out bytes.Buffer
		Write(&out, Input{Repo: t.TempDir(), Path: "x.md", Branch: "feat/x", Src: doc(c.substacks, rows)})
		if !strings.Contains(out.String(), "slice: none started\n"+c.want) {
			t.Errorf("substacks %s: status =\n%s\nwant a line %q after the slice line", c.substacks, out.String(), c.want)
		}
	}
	var out bytes.Buffer
	Write(&out, Input{Repo: t.TempDir(), Path: "x.md", Branch: "feat/x", Src: doc("", rows)})
	if strings.Contains(out.String(), "substacks:") {
		t.Errorf("an unanswered substacks key printed a line:\n%s", out.String())
	}
	for _, invalid := range []string{"banana", "4,2", "2,6", "0"} {
		var out bytes.Buffer
		Write(&out, Input{Repo: t.TempDir(), Path: "x.md", Branch: "feat/x", Src: doc(invalid, rows)})
		if strings.Contains(out.String(), "substacks:") {
			t.Errorf("an invalid substacks value %q printed a line:\n%s", invalid, out.String())
		}
	}
}

func TestWriteNamesTheSubstackReadyToDeliver(t *testing.T) {
	doc := func(publish, t1, t2, t3 string) []byte {
		return []byte("---\ntask: x\nbranch: feat/x\nbase-commit:\nbudget: 400\n" + publish + "substacks: 1\nslices:\n  - 1 a T1\n  - 2 b T2\n  - 3 c T3\n---\n\n## Tasks\n\n" +
			"- [" + t1 + "] T1 S1 a: a. Route: inline.\n- [" + t2 + "] T2 S1 b: b. Route: inline.\n- [" + t3 + "] T3 S1 c: c. Route: inline.\n")
	}
	for _, c := range []struct{ publish, t1, t2, t3, want string }{
		{"", " ", " ", " ", "substacks: 1-1, 2-3\n"},
		{"", "x", " ", " ", "substacks: 1-1, 2-3; ready to deliver: 1-1\n"},
		{"publish: substack\n", "x", "x", " ", "substacks: 1-1, 2-3; ready to deliver: 1-1\n"},
		{"", "x", "x", "x", "substacks: 1-1, 2-3; ready to deliver: 2-3\n"},
		{"publish: end\n", "x", " ", " ", "substacks: 1-1, 2-3\n"},
		{"publish: slice\n", "x", "x", "x", "substacks: 1-1, 2-3\n"},
	} {
		var out bytes.Buffer
		Write(&out, Input{Repo: t.TempDir(), Path: "x.md", Branch: "feat/x", Src: doc(c.publish, c.t1, c.t2, c.t3)})
		if !strings.Contains(out.String(), "\n"+c.want) {
			t.Errorf("%q with tasks [%s][%s][%s]: status =\n%s\nwant a line %q", c.publish, c.t1, c.t2, c.t3, out.String(), c.want)
		}
	}
}
