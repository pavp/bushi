package taskdoc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const droppedTask = "- [-] T1 S1 parse: parse the document. Route: inline."

func TestADroppedTaskNeedsALogEntryTaggedWithIt(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "- [ ] T1 S1 parse: parse the document. Route: inline.", droppedTask, 1)
	r := Check("demo", []byte(src))
	if !strings.Contains(texts(r.Errors), "T1 is [-] without a Log entry saying why; append \"- L<n> <date> decision [T1]: dropped, <why, with the user's words>\" or a user entry tagged [T1]") {
		t.Errorf("errors %q", texts(r.Errors))
	}
	for _, entry := range []string{"- L2 2026-12-07 decision [T1]: dropped, the user said \"no hace falta\"\n", "- L2 2026-12-07 user [T1]: \"quita T1\"\n"} {
		if r := Check("demo", []byte(src+entry)); len(r.Errors) != 0 {
			t.Errorf("%q: errors %q", entry, texts(r.Errors))
		}
	}
	if r := Check("demo", []byte(src+"- L2 2026-12-07 note [T1]: dropped\n")); !strings.Contains(texts(r.Errors), "T1 is [-] without a Log entry") {
		t.Errorf("a note entry accepted: %q", texts(r.Errors))
	}
}

func TestTheStatusErrorNamesTheDroppedMark(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "- [ ] T1", "- [~] T1", 1)
	if r := Check("demo", []byte(src)); !strings.Contains(texts(r.Errors), "T1 has status [~]; a task is [ ] or [x], [?] while it waits on the user's answer, or [-] when dropped, with a user or decision Log entry tagged with it") {
		t.Errorf("errors %q", texts(r.Errors))
	}
}

func TestADroppedTaskIsClosedButNotDone(t *testing.T) {
	src := []byte("- [-] T1 S1 a: a. Route: inline.\n- [ ] T2 S1 b: b. Route: inline.\n")
	tasks := Tasks(src)
	if !tasks[0].Done || !tasks[0].Dropped || tasks[1].Done || tasks[1].Dropped {
		t.Errorf("Tasks = %+v", tasks)
	}
	if next, ok := NextTask(src); !ok || next.ID != "T2" {
		t.Errorf("NextTask = %v, %v; want T2", next, ok)
	}
	if got, ok := ReadySubstack(readyDoc("", "1", "-x ")); !ok || got != (Substack{1, 1}) {
		t.Errorf("ReadySubstack with a dropped task = %v, %v", got, ok)
	}
}

func TestASpecWhoseTasksAreDroppedAsksForNoEvidence(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "- [ ] T1 S1 parse: parse the document. Route: inline.", droppedTask, 1) + "- L2 2026-12-07 decision [T1]: dropped, the user moved it\n"
	r := Check("demo", []byte(src))
	if len(r.Errors) != 0 || strings.Contains(texts(r.Warnings), "S1") {
		t.Errorf("errors %q, warnings %q", texts(r.Errors), texts(r.Warnings))
	}
}

func TestCompactKeepsTheEntryThatDropsATask(t *testing.T) {
	repo := repoOnFeature(t, "feat/x")
	src := string(sizedDoc(15, 0))
	src = strings.Replace(src, "\n## Specs\n", "\n## Specs\n\n- S1 [test]: a.\n", 1)
	src = strings.Replace(src, "\n## Tasks\n", "\n## Tasks\n\n- [-] T1 S1 a: a. Route: inline.\n", 1)
	src = strings.Replace(src, "- L2 2026-11-28 note: entry 2\n", "- L2 2026-11-28 decision [T1]: dropped, the user moved it\n", 1)
	path := filepath.Join(repo, Dir, "x.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := Check("x", []byte(src)); len(r.Errors) > 0 {
		t.Fatalf("the document is invalid before compacting: %v", r.Errors)
	}
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "- L2 2026-11-28 decision [T1]: dropped") {
		t.Errorf("the entry that drops T1 was archived:\n%s", got)
	}
	if r := Check("x", got); len(r.Errors) > 0 {
		t.Errorf("the compacted document is invalid: %v", r.Errors)
	}
}

func TestOnlyAUserOrDecisionEntryTaggedWithTheTaskRecordsTheDrop(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "- [ ] T1 S1 parse: parse the document. Route: inline.", droppedTask, 1)
	for _, c := range []struct {
		entry string
		ok    bool
	}{
		{"- L2 2026-12-07 decision [S1,T1]: dropped\n", true},
		{"- L2 2026-12-07 decision [T1,S1]: dropped\n", true},
		{"- L2 2026-12-07 evidence [T1]: x\n", false},
		{"- L2 2026-12-07 decision [T10]: dropped\n", false},
		{"- L2 2026-12-07 decision: dropped T1\n", false},
	} {
		r := Check("demo", []byte(src+c.entry))
		if got := !strings.Contains(texts(r.Errors), "T1 is [-] without a Log entry"); got != c.ok {
			t.Errorf("%q: accepted = %v, want %v (errors %q)", c.entry, got, c.ok, texts(r.Errors))
		}
	}
}

func TestTheClosingProofWarningNamesDroppedTasks(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "- [ ] T1 S1 parse: parse the document. Route: inline.", "- [x] T1 S1 parse: parse the document. Route: inline. Commit abc1234.\n- [-] T2 S1 rules: r. Route: inline.", 1) + "- L2 2026-12-07 decision [T2]: dropped\n"
	if r := Check("demo", []byte(src)); !strings.Contains(texts(r.Warnings), "every task is [x] or [-] but the closing proof is missing") {
		t.Errorf("errors %q, warnings %q", texts(r.Errors), texts(r.Warnings))
	}
}
