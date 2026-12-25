package claude

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/taskdoc"
)

// sessionStartCeiling is the alert ceiling, in estimated tokens (characters / 4), for the
// SessionStart context of a valid task document with every size and content warning, and apart from it for the task
// document rules sent with it, which left the start-up text.
const sessionStartCeiling = 500

func TestSessionStartContextOfAValidDocumentStaysUnderTheCeiling(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	var log, notes strings.Builder
	for i := 2; i <= 31; i++ {
		fmt.Fprintf(&log, "- L%d 2026-11-28 note: entry %d\n", i, i)
	}
	for i := 0; i < 61; i++ {
		fmt.Fprintf(&notes, "- note %d %s\n", i, strings.Repeat("x", 400))
	}
	doc := strings.Replace(hookDoc, "## Notes\n", "## Notes\n\n"+notes.String(), 1)
	doc = strings.Replace(doc, "- S1 [test]: words\n", "- S1 [test]: words\n- S2 [test]: unreferenced\n", 1) + log.String()
	putDoc(t, repo, "demo", doc)
	gone := filepath.Join(repo, taskdoc.Dir, "old.md")
	if err := taskdoc.Backup(repo, gone, []byte(strings.Replace(hookDoc, "task: demo", "task: old", 1))); err != nil {
		t.Fatal(err)
	}
	got := runSessionStart(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	for _, want := range []string{"taskDocTokensK", "taskLogEntries", "taskNotesLines", "S2 is not referenced", "old.md"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the worst case lacks %q; the fixture no longer covers it:\n%s", want, got)
		}
	}
	rules, err := content.TaskDocumentRules()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, rules) || len(rules)/4 > sessionStartCeiling {
		t.Errorf("the task document rules are missing or over the %d ceiling: about %d estimated tokens", sessionStartCeiling, len(rules)/4)
	}
	got = strings.Replace(got, rules, "", 1)
	tokens := len(got) / 4
	t.Logf("SessionStart context with every warning: about %d estimated tokens (ceiling %d)", tokens, sessionStartCeiling)
	if tokens > sessionStartCeiling {
		t.Errorf("SessionStart context is about %d estimated tokens, over the %d ceiling", tokens, sessionStartCeiling)
	}
}

func TestAnInvalidDocumentReportIsTruncatedAtTheFieldLimit(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	var bad strings.Builder
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&bad, "- not a log entry %d\n", i)
	}
	putDoc(t, repo, "demo", hookDoc+bad.String())
	got := runSessionStart(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	if len(got) > fieldLimit+100 || !strings.HasSuffix(got, "run bushi task check for the full list)") {
		t.Errorf("report of %d characters, ends %q", len(got), got[max(0, len(got)-80):])
	}
}
