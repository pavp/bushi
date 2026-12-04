package claude

import (
	"strings"
	"testing"
)

func commitHook(t *testing.T, cwd string) string {
	t.Helper()
	return runSizeHook(t, map[string]any{"session_id": "s1", "cwd": cwd, "tool_name": "Bash", "tool_input": map[string]any{"command": "git commit -m x"}})
}

func verifierNote(context string) string {
	for _, line := range strings.Split(context, "\n") {
		if strings.Contains(line, "bushi-verifier") {
			return line
		}
	}
	return ""
}

func TestACommitNamingItemOneOrTwoSaysTheVerifierIsDueAtTheSliceClose(t *testing.T) {
	for _, c := range []struct{ name, subject, item string }{
		{"internal/auth/token.go", "feat(auth): add tokens", "item 2"},
		{"a.go", "feat: drop the column\n\nRisk: item 1 (drops stored data)", "item 1"},
	} {
		withBushiConfig(t)
		repo := repoOnBranch(t, "feat/x")
		base := shortHead(t, repo)
		commitFile(t, repo, c.name, "package x\n", c.subject)
		head := shortHead(t, repo)
		got := verifierNote(commitHook(t, repo))
		if !strings.Contains(got, head+" names "+c.item) || !strings.Contains(got, "a bushi-verifier is due at this slice's close") ||
			!strings.Contains(got, "baseline "+base) || !strings.Contains(got, "HEAD "+head) {
			t.Errorf("%s: note = %q", c.name, got)
		}
		if strings.Contains(got, "git ") || strings.Contains(got, "remove") || strings.Contains(got, "clean") {
			t.Errorf("%s: the note names git commands or cleanup: %q", c.name, got)
		}
	}
}

func TestACommitNamingNoItemOneOrTwoSaysNothingAboutTheVerifier(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	if got := verifierNote(commitHook(t, repo)); got != "" {
		t.Errorf("an item 5 commit: note = %q", got)
	}
}
