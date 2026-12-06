package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTheGateLetsTheEvidenceFolderThrough(t *testing.T) {
	repo, _ := gateRepo(t, "")
	evidence := filepath.Join(repo, ".git", "bushi", "evidence", "feat-x", "abc1234", "pr-block.md")
	if got := editRefusal(t, repo, "Write", evidence); got != "" {
		t.Errorf("evidence write refused while the plan waits: %q", got)
	}
	for p, want := range map[string]string{filepath.Join(repo, ".git", "bushi", "plan-gate.json"): "is Bushi's state", filepath.Join(repo, "a.go"): "waits for the user's approval"} {
		if got := editRefusal(t, repo, "Write", p); !strings.Contains(got, want) {
			t.Errorf("%s: refusal %q", p, got)
		}
	}
}
