package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreToolUseBashRequiresARiskTrailerNamingTheRaisedItems(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "go.mod", "module x\n")
	stage(t, repo, "a.go", "package x\n")
	heredoc := "git commit -m \"$(cat <<'EOF'\nfeat: add the module\n\nBody.\n\n%s\nEOF\n)\""
	for _, tt := range []struct{ name, cmd, want string }{
		{"no trailer", `git commit -m "feat: add the module"`, "no Risk trailer"},
		{"risk in prose", `git commit -m "feat: add the module" -m "Lowers the risk: none of it."`, "no Risk trailer"},
		{"omits a raised item", `git commit -m "feat: add the module" -m "Risk: none"`, "Risk: item 5 (dependency manifest: go.mod)"},
		{"heredoc omits an item", strings.Replace(heredoc, "%s", "Risk: item 2 (auth)", 1), "item 5"},
		{"declares the item", `git commit -m "feat: add the module" -m "Risk: item 5 (go.mod)"`, ""},
		{"heredoc declares it", strings.Replace(heredoc, "%s", "Risk: item 5 (go.mod)", 1), ""},
		{"message from a file", `git commit -F msg.txt`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := runPreToolUseBash(t, repo, tt.cmd, "bushi-writer")
			if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
				t.Errorf("reason = %q; want %q", got, tt.want)
			}
		})
	}
}

func TestPostCheckReadsTheTrailerOfAMessageItCouldNotReadBefore(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	msg := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(msg, []byte("feat: add the module\n\nRisk: none\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "go.mod", "module x\n")
	cmd := "git commit -F " + msg
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-F", msg)
	got := runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": cmd}})
	for _, want := range []string{"bushi ", "item 5 (dependency manifest: go.mod)", "git commit --amend"} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q: %q", want, got)
		}
	}
	stage(t, repo, "a.go", "package x\n")
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-F", msg)
	if got := runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": cmd}}); got != "" {
		t.Errorf("a file message with a complete trailer: %q", got)
	}
}
