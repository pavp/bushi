package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func journal(t *testing.T, repo string) []string {
	t.Helper()
	file, _ := planGateFile(repo)
	data, _ := os.ReadFile(filepath.Join(filepath.Dir(file), "plan-gate.log"))
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestThePlanGateJournalRecordsEveryTransitionBesideTheState(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := journal(t, repo)
	if len(lines) != 1 || !strings.Contains(lines[0], "post-tool-use") || !strings.Contains(lines[0], doc+": created") {
		t.Fatalf("after the first write: %q", lines)
	}
	dir, _ := configDir()
	if !strings.Contains(lines[0], "bushi "+Version) || !strings.Contains(lines[0], "config "+dir) {
		t.Errorf("the line does not name the bushi version and the config directory: %q", lines[0])
	}

	approve(t, repo, doc, "stacked", "si, stacked")
	lines = journal(t, repo)
	if last := lines[len(lines)-1]; !strings.Contains(last, "approved false -> true") || !strings.Contains(last, "delivery \"\" -> \"stacked\"") {
		t.Errorf("after the approval: %q", lines)
	}

	n := len(lines)
	postToolUse(t, repo, doc)
	if lines = journal(t, repo); len(lines) != n {
		t.Errorf("a write that changed nothing added %q", lines[n:])
	}

	src := withLog("stacked", approval(2, "si, stacked"))
	writeGateDoc(t, repo, doc, strings.Replace(src, "  - 1 one T1\n  - 2 two T2\n", "  - 1 one T1,T2\n", 1))
	lines = journal(t, repo)
	if last := lines[len(lines)-1]; !strings.Contains(last, "approved true -> false") || !strings.Contains(last, "fingerprint ") || !strings.Contains(last, "core ") {
		t.Errorf("after the plan changed: %q", lines)
	}
	if strings.Contains(strings.Join(lines, "\n"), "si, stacked") {
		t.Errorf("the journal holds prompt text: %q", lines)
	}
	if log, _ := os.ReadFile(filepath.Join(dir, "bushi", "hook.log")); !strings.Contains(string(log), "approval reset for ") || !strings.Contains(string(log), filepath.Join(".bushi", "tasks", "x.md")) {
		t.Errorf("hook.log lost the approval reset line: %q", log)
	}
}

func TestThePlanGateJournalRecordsAnUnreadableStateOnce(t *testing.T) {
	repo, doc := gateRepo(t, "stacked")
	file, _ := planGateFile(repo)
	if err := os.WriteFile(file, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	n := len(journal(t, repo))
	writeGateDoc(t, repo, doc, strings.Replace(gateDoc, "DELIVERY", "stacked", 1))
	lines := journal(t, repo)[n:]
	unreadable := 0
	for _, l := range lines {
		if strings.Contains(l, "unreadable") {
			unreadable++
		}
	}
	if unreadable != 1 || !strings.Contains(strings.Join(lines, "\n"), doc+": created") {
		t.Errorf("after a corrupt state: %q", lines)
	}
}
