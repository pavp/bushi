package claude

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestAnEvidencePathIsJudgedAfterCleaning(t *testing.T) {
	repo, _ := gateRepo(t, "")
	evidence := filepath.Join(repo, ".git", "bushi", "evidence")
	for p, pass := range map[string]bool{
		evidence + "/a/../../plan-gate.json": false,
		evidence:                             true,
		evidence + "/./x.md":                 true,
	} {
		if got := editRefusal(t, repo, "Write", p); (got == "") != pass {
			t.Errorf("%s: want pass=%v, refusal %q", p, pass, got)
		}
	}
}

func TestABashCallAfterAPromptSetACorruptStateAsideRefusesEdits(t *testing.T) {
	repo, _ := gateRepo(t, "")
	file, _ := planGateFile(repo)
	if err := os.WriteFile(file, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	userSays(t, repo, "hola")
	if _, err := os.Stat(file + ".corrupt"); err != nil {
		t.Errorf("the prompt did not set the corrupt state aside: %v", err)
	}
	if got := refused(t, repo); got != "" {
		t.Errorf("an edit before the Bash call: %q", got)
	}
	pbBash(t, repo, "ls")
	if got := refused(t, repo); got == "" {
		t.Error("an edit after the Bash call passed while the plan waits")
	}
}

// A Bash call never repairs a corrupt state: only a prompt or a document write sets it aside.
func TestBashCallsLeaveACorruptStateInPlace(t *testing.T) {
	repo, _ := gateRepo(t, "")
	file, _ := planGateFile(repo)
	if err := os.WriteFile(file, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	pbBash(t, repo, "ls")
	pbBash(t, repo, "ls")
	if got := refused(t, repo); got != "" {
		t.Errorf("an edit after Bash calls on a corrupt state: %q", got)
	}
	if data, _ := os.ReadFile(file); !bytes.Equal(data, []byte("{not json")) {
		t.Errorf("state = %q", data)
	}
	if _, err := os.Stat(file + ".corrupt"); err == nil {
		t.Error("a Bash call set the corrupt state aside")
	}
}
