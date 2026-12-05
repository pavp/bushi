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
	for _, p := range []string{filepath.Join(repo, ".git", "bushi", "plan-gate.json"), filepath.Join(repo, "a.go")} {
		if got := editRefusal(t, repo, "Write", p); !strings.Contains(got, "waits for the user's approval") {
			t.Errorf("%s: refusal %q", p, got)
		}
	}
}
