package claude

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/atomicfile"
)

// gateWith saves a gate state holding the given documents and returns its file.
func gateWith(t *testing.T, repo string, docs ...string) string {
	t.Helper()
	file, ok := planGateFile(repo)
	if !ok {
		t.Fatal("no gate file")
	}
	st := map[string]planApproval{}
	for _, d := range docs {
		st[d] = planApproval{Fingerprint: "fp-" + filepath.Base(d), Approved: true, Delivery: "stacked", Prompts: []string{"yes"}}
	}
	if err := savePlanGate(file, "test", st); err != nil {
		t.Fatal(err)
	}
	return file
}

func touchDoc(t *testing.T, repo, name string) string {
	t.Helper()
	doc := filepath.Join(repo, ".bushi", "tasks", name+".md")
	if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return realPath(doc)
}

func TestDropGateKeysRemovesTheArchivedKeyByItsResolvedPath(t *testing.T) {
	repo := repoOnBranch(t, "feat/x")
	archived, other := touchDoc(t, repo, "done"), touchDoc(t, repo, "live")
	file := gateWith(t, repo, archived, other)
	before, _ := loadPlanGate(file)
	// The unresolved path (macOS temp dirs sit behind a symlink) and a document already moved away.
	raw := filepath.Join(repo, ".bushi", "tasks", "done.md")
	if err := os.Remove(raw); err != nil {
		t.Fatal(err)
	}
	removed, err := DropGateKeys(repo, raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(removed, []string{archived}) {
		t.Errorf("removed = %v, want [%s]", removed, archived)
	}
	st, _ := loadPlanGate(file)
	if _, ok := st[archived]; ok || len(st) != 1 || !reflect.DeepEqual(st[other], before[other]) {
		t.Errorf("state after = %+v, want only the live document's entry, untouched", st)
	}
}

func TestDropGateKeysDropsKeysOfDocumentsThatAreGone(t *testing.T) {
	repo := repoOnBranch(t, "feat/x")
	archived, live := touchDoc(t, repo, "done"), touchDoc(t, repo, "live")
	dead := filepath.Join(repo, ".bushi", "tasks", "deleted.md")
	file := gateWith(t, repo, archived, live, dead)
	removed, err := DropGateKeys(repo, archived, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{archived, dead}
	sort.Strings(want)
	if !reflect.DeepEqual(removed, want) {
		t.Errorf("removed = %v, want %v", removed, want)
	}
	if st, _ := loadPlanGate(file); len(st) != 1 || !st[live].Approved {
		t.Errorf("state after = %+v, want only %s", st, live)
	}
}

func TestDropGateKeysDryRunReportsAndChangesNothing(t *testing.T) {
	repo := repoOnBranch(t, "feat/x")
	archived := touchDoc(t, repo, "done")
	dead := filepath.Join(repo, ".bushi", "tasks", "deleted.md")
	file := gateWith(t, repo, archived, dead)
	before, _ := os.ReadFile(file)
	removed, err := DropGateKeys(repo, archived, true)
	if err != nil || len(removed) != 2 {
		t.Fatalf("dry run = %v, %v", removed, err)
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("the dry run rewrote the state:\n%s\n%s", before, after)
	}
}

func TestDropGateKeysWithNothingToDropIsNotAnError(t *testing.T) {
	repo := repoOnBranch(t, "feat/x")
	doc := touchDoc(t, repo, "done")
	if removed, err := DropGateKeys(repo, doc, false); err != nil || len(removed) != 0 {
		t.Errorf("no state file: %v, %v", removed, err)
	}
	live := touchDoc(t, repo, "live")
	file := gateWith(t, repo, live)
	before, _ := os.ReadFile(file)
	if removed, err := DropGateKeys(repo, doc, false); err != nil || len(removed) != 0 {
		t.Errorf("no key: %v, %v", removed, err)
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("a state with nothing to drop was rewritten")
	}
}

func TestDropGateKeysReportsACorruptStateAndLeavesItAlone(t *testing.T) {
	repo := repoOnBranch(t, "feat/x")
	file, _ := planGateFile(repo)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("{nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := DropGateKeys(repo, touchDoc(t, repo, "done"), false); err == nil {
		t.Error("a corrupt state was not reported")
	}
	if got, _ := os.ReadFile(file); string(got) != "{nope" {
		t.Errorf("the corrupt state was changed: %q", got)
	}
}

func TestDropGateKeysWaitsForTheStateLock(t *testing.T) {
	repo := repoOnBranch(t, "feat/x")
	archived := touchDoc(t, repo, "done")
	file := gateWith(t, repo, archived)
	unlock, err := atomicfile.Lock(file)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := DropGateKeys(repo, archived, false); done <- err }()
	select {
	case <-done:
		t.Fatal("changed the state while another holder had the lock")
	case <-time.After(200 * time.Millisecond):
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if st, _ := loadPlanGate(file); len(st) != 0 {
		t.Errorf("state after = %+v", st)
	}
}
