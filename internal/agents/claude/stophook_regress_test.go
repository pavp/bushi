package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gateBytes returns plan-gate.json's bytes, empty when it does not exist.
func gateBytes(t *testing.T, repo string) string {
	t.Helper()
	file, _ := planGateFile(repo)
	b, _ := os.ReadFile(file)
	return string(b)
}

func stopAs(t *testing.T, repo, session string) hookOutput {
	t.Helper()
	return runStop(t, map[string]any{"session_id": session, "cwd": repo, "last_assistant_message": "Done. Risk: none"})
}

// S3: a substack finished by a Bash write (no hook ran) is asked about once per session, and Stop never
// writes plan-gate.json.
func TestStopProbeStopAsksForASubstackFinishedByBashAndNeverWritesTheGate(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	lines := []string{approval(2, "si, stacked")}
	writeGateDoc(t, repo, doc, substackGateDoc(false, lines...))
	writeGateDocRaw(t, repo, doc, substackGateDoc(true, append(lines, "- L3 2026-12-02 note: slice 1 done")...))
	before := gateBytes(t, repo)
	got := stopAs(t, repo, "s1")
	if got.Decision != "block" || !strings.Contains(got.Reason, "Substack 1-1 is finished") || !strings.Contains(got.Reason, "now or later") {
		t.Fatalf("first stop: %+v", got)
	}
	if again := stopAs(t, repo, "s1"); again.Decision != "" {
		t.Errorf("second stop same session: %+v", again)
	}
	if other := stopAs(t, repo, "s2"); other.Decision != "block" {
		t.Errorf("another session: %+v", other)
	}
	if after := gateBytes(t, repo); after != before {
		t.Errorf("Stop wrote plan-gate.json:\n%s\n---\n%s", before, after)
	}
}

// S3 (L28 finding 1): a reply sent before the gate recorded the wait (substack finished by a Bash write)
// is kept, so the answer entry quoting it opens the gate.
func TestStopProbeAReplyBeforeTheGateRecordedTheWaitAnswersTheSubstack(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	lines := []string{approval(2, "si, stacked")}
	writeGateDoc(t, repo, doc, substackGateDoc(false, lines...))
	lines = append(lines, "- L3 2026-12-02 note: slice 1 done")
	writeGateDocRaw(t, repo, doc, substackGateDoc(true, lines...))
	userSays(t, repo, "later")
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, substackAnswer(4, "1-1", "later"))...))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("edit refused after the answer: %q", got)
	}
}

// S3 negative: an answer entry written in the same Bash write that finishes the substack, quoting a prompt sent
// before it finished, does not count even after the next prompt.
func TestStopProbeAnAnswerQuotingAPromptFromBeforeTheFinishDoesNotCount(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	lines := []string{approval(2, "si, stacked")}
	writeGateDoc(t, repo, doc, substackGateDoc(false, lines...))
	userSays(t, repo, "later")
	writeGateDocRaw(t, repo, doc, substackGateDoc(true, append(lines, "- L3 2026-12-02 note: slice 1 done", substackAnswer(4, "1-1", "later"))...))
	userSays(t, repo, "ok")
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "substack 1-1") {
		t.Errorf("edit not refused: %q", got)
	}
	// The edit refusal already asked in s1; another session shows the substack still waits.
	if got := stopAs(t, repo, "s2"); got.Decision != "block" {
		t.Errorf("stop: %+v", got)
	}
}

// Regression: a corrupt plan-gate.json must not drop the Risk-line block Stop gave before.
func TestStopProbeCorruptGateKeepsTheRiskBlock(t *testing.T) {
	repo, doc := gateRepo(t, "")
	finishSubstack(t, repo, doc)
	runSessionStart(t, map[string]any{"session_id": "s9", "cwd": repo, "source": "startup"})
	file, _ := planGateFile(repo)
	if err := os.WriteFile(file, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ownWork(t, repo, "s9")
	raw, _ := json.Marshal(map[string]any{"session_id": "s9", "cwd": repo, "last_assistant_message": "Risk: none"})
	var out bytes.Buffer
	err := Stop(bytes.NewReader(raw), &out)
	t.Logf("err=%v out=%s", err, out.String())
	if err != nil || !strings.Contains(out.String(), "[R5]") {
		t.Errorf("Risk block lost with a corrupt plan-gate.json: err=%v out=%q", err, out.String())
	}
}
