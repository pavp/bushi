package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// journalEvent is the hook event a journal line names, the word after its time.
func journalEvent(line string) string {
	if f := strings.Fields(line); len(f) > 1 {
		return f[1]
	}
	return ""
}

func TestJournalNamesSkipAndPromptEvent(t *testing.T) {
	repo, _ := gateRepo(t, "")
	userSays(t, repo, skipWords)
	l := journal(t, repo)
	if last := l[len(l)-1]; journalEvent(last) != "user-prompt-submit" || !strings.Contains(last, "skip none -> ") {
		t.Errorf("skip: %q", l)
	}
}

func TestJournalNamesABashWriteOfTheDocument(t *testing.T) {
	repo, doc := gateRepo(t, "")
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, []byte(strings.Replace(string(src), "  - 1 one T1\n  - 2 two T2\n", "  - 1 one T1,T2\n", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	settleShellWrite(repo)
	l := journal(t, repo)
	if last := l[len(l)-1]; journalEvent(last) != "post-tool-use-bash" || !strings.Contains(last, "fingerprint ") {
		t.Errorf("a Bash write of the document: %q", l)
	}
}

func TestJournalRecordsArchiveRemoval(t *testing.T) {
	repo, doc := gateRepo(t, "")
	if _, err := DropGateKeys(repo, doc, false); err != nil {
		t.Fatal(err)
	}
	l := journal(t, repo)
	if last := l[len(l)-1]; !strings.Contains(last, " task archive ") || !strings.HasSuffix(last, ": removed") {
		t.Errorf("archive: %q", l)
	}
}

func TestJournalFailureNeverFailsTheSave(t *testing.T) {
	repo, doc := gateRepo(t, "")
	file, _ := planGateFile(repo)
	j := filepath.Join(filepath.Dir(file), "plan-gate.log")
	if err := os.Remove(j); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(j, 0o755); err != nil {
		t.Fatal(err)
	}
	approve(t, repo, doc, "stacked", "si, stacked")
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("approval lost when the journal cannot be written: %q", got)
	}
}

func TestJournalRotatesLikeTheHookLog(t *testing.T) {
	repo, doc := gateRepo(t, "")
	file, _ := planGateFile(repo)
	j := filepath.Join(filepath.Dir(file), "plan-gate.log")
	if err := os.WriteFile(j, []byte(strings.Repeat("x", 64<<10)), 0o644); err != nil {
		t.Fatal(err)
	}
	approve(t, repo, doc, "stacked", "si, stacked")
	if fi, err := os.Stat(j + ".1"); err != nil || fi.Size() != 64<<10 {
		t.Errorf("no rotated copy: %v", err)
	}
	if l := journal(t, repo); len(l) == 0 || !strings.Contains(l[len(l)-1], "approved false -> true") {
		t.Errorf("after rotation: %q", l)
	}
}
