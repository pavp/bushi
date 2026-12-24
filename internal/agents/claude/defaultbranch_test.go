package claude

import (
	"strings"
	"testing"
)

const setHead = "git remote set-head origin -a"

func bashAs(t *testing.T, repo, session, cmd string) string {
	t.Helper()
	return hookText(t, PreToolUseBash, map[string]any{"cwd": repo, "session_id": session, "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}})
}

func TestAnUnknownDefaultBranchIsToldOnceAndRefusesNothing(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "branch", "-m", "main", "develop")
	for i, cmd := range []string{"echo \"Risk: none\" && git commit --allow-empty -m 'feat: b'", "git push origin feat/x", "gh pr create --fill"} {
		session := "s" + string(rune('a'+i))
		if out := bashAs(t, repo, session, cmd); refusedCall(out) || !strings.Contains(out, "git config init.defaultBranch") {
			t.Errorf("%s without origin: %s", cmd, out)
		}
		if out := bashAs(t, repo, session, cmd); out != "" {
			t.Errorf("%s: told again: %s", cmd, out)
		}
	}
	gitIn(t, repo, "remote", "add", "origin", t.TempDir())
	if out := bashAs(t, repo, "s2", "git push origin feat/x"); refusedCall(out) || strings.Count(out, setHead) != 1 {
		t.Errorf("with origin: %s", out)
	}
	gitIn(t, repo, "config", "init.defaultBranch", "develop")
	if out := bashAs(t, repo, "s3", "git push origin feat/x"); out != "" {
		t.Errorf("once known: %s", out)
	}
}
