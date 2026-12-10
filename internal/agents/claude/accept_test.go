package claude

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAnEchoDeclarationTakesThePlaceOfTheTrailer(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "go.mod", "module x\n")
	stage(t, repo, "a.go", "package x\n")
	const commit = `git commit -m "feat: add the module"`
	for _, tt := range []struct{ name, cmd, want string }{
		{"echo before", `echo "Risk: item 5 (go.mod)" && ` + commit, ""},
		{"echo after", commit + `; echo "Risk: item 5"`, ""},
		{"echo and trailer together", `echo "Risk: item 2 (guard)" && ` + commit + ` -m "Risk: item 5 (go.mod)"`, ""},
		{"echo omits a raised item", `echo "Risk: none" && ` + commit, "Risk: item 5 (dependency manifest: go.mod)"},
		{"echo and trailer both omit it", `echo "Risk: item 2 (guard)" && ` + commit + ` -m "Risk: none"`, "Risk: item 5 (dependency manifest: go.mod)"},
		{"heredoc is not read", "cat <<EOF\nRisk: item 5 (go.mod)\nEOF\n" + commit, "no Risk trailer"},
		{"here-string is not read", `cat <<< "Risk: item 5 (go.mod)" && ` + commit, "no Risk trailer"},
		{"variable is not read", `R="Risk: item 5 (go.mod)"; echo "$R" && ` + commit, "no Risk trailer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := runPreToolUseBash(t, repo, tt.cmd, "bushi-writer")
			if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
				t.Errorf("reason = %q; want %q", got, tt.want)
			}
		})
	}
}

// Risk text that reaches the shell other than through echo is not read: an accepted gap.
func TestARiskLineInAHeredocDeclaresNothing(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package x\n")
	cmd := "cat <<EOF\nRisk: item 2 (guard)\nEOF\n" + `git commit -m "feat: a" -m "Risk: none"`
	if decision, reason := preBash(t, repo, cmd, "toolu_gap", nil); decision != "" {
		t.Fatalf("%q", reason)
	}
	for _, p := range pendingIn(t, repo) {
		if slices.Contains(p.Items, 2) {
			t.Errorf("a heredoc Risk line was read: %+v", p)
		}
	}
}

func TestAnEchoedItemTwoIsRefusedOnTheDefaultBranch(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "session.go", "package x\n")
	got := runPreToolUseBash(t, repo, `echo "Risk: item 2 (token check)" && git commit -m "feat: session"`, "")
	if !strings.Contains(got, onDefaultBranch) || !strings.Contains(got, "item 2") {
		t.Errorf("echoed item 2 on main: %q", got)
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 3 (shared)" && git commit -m "feat: session"`, ""); strings.Contains(got, onDefaultBranch) {
		t.Errorf("echoed item 3 on main: %q", got)
	}
}

func TestASkipUnderAnEchoedItemSixPasses(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a_test.go", "func TestA(t *testing.T) { "+skipCall+" }\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 6 (needs a network)" && git commit -m "test: a"`, ""); got != "" {
		t.Errorf("a skip under an echoed item 6: %q", got)
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 5 (deps)" && git commit -m "test: a"`, ""); !strings.Contains(got, "a_test.go:1") {
		t.Errorf("another echoed item does not cover the skip: %q", got)
	}
}

func TestPostCheckTakesTheBoundDeclarationOfAnUnreadMessage(t *testing.T) {
	for _, c := range []struct{ marker, want string }{
		{`echo "Risk: item 5 (go.mod)"`, ""},
		{`echo "Risk: none"`, "item 5 (dependency manifest: go.mod)"},
	} {
		repo := repoOnBranch(t, "feat/demo")
		msg := filepath.Join(t.TempDir(), "msg.txt")
		if err := os.WriteFile(msg, []byte("feat: add the module\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		stage(t, repo, "go.mod", "module x\n")
		cmd := c.marker + " && git commit -F " + msg
		if decision, reason := preBash(t, repo, cmd, "toolu_f", nil); decision != "" {
			t.Fatalf("%s: %q", cmd, reason)
		}
		gitIn(t, repo, "commit", "-q", "-F", msg)
		got := runSizeHook(t, map[string]any{"cwd": repo, "tool_use_id": "toolu_f", "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}})
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: report %q; want %q", cmd, got, c.want)
		}
	}
}

func TestAPushInTheCommandOfAMarkedCommitIsRefused(t *testing.T) {
	const sameCommand = "in the same command"
	for _, c := range []struct {
		cmd    string
		denied bool
	}{
		{`echo "Risk: item 2 (guard)" && git commit -m "feat: a" && git push`, true},
		{`git commit -m "feat: a"; echo "Risk: item 5 (deps)"; git push origin HEAD`, true},
		{`echo "Risk: none" && git commit -m "feat: a" && git push`, false},
		{`echo "Risk: item 2 (guard)" && git commit -m "feat: a"`, false},
		{`git push; echo "Risk: item 3 (g)" && git commit -m "feat: a"`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && git -C . push`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && sh -c "git push"`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && env git push`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && { git push; }`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && if true; then git push; fi`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && time git push`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && /usr/bin/git push`, true},
	} {
		repo := repoOnBranch(t, "feat/demo")
		stage(t, repo, "a.go", "package x\n")
		got := runPreToolUseBash(t, repo, c.cmd, "")
		if strings.Contains(got, sameCommand) != c.denied {
			t.Errorf("%s: %q", c.cmd, got)
		}
	}
}
