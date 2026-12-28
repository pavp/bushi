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
		{"echo and trailer together", `echo "Risk: item 5 (go.mod)" && ` + commit + ` -m "Risk: item 5 (go.mod)"`, "message carries a Risk line"},
		{"echo omits a raised item", `echo "Risk: none" && ` + commit, "Risk: item 5 (dependency manifest: go.mod)"},
		{"echo and trailer both omit it", `echo "Risk: item 2 (guard)" && ` + commit + ` -m "Risk: none"`, "Risk: item 5 (dependency manifest: go.mod)"},
		{"heredoc is not read", "cat <<EOF\nRisk: item 5 (go.mod)\nEOF\n" + commit, "no risk declaration"},
		{"here-string is not read", `cat <<< "Risk: item 5 (go.mod)" && ` + commit, "no risk declaration"},
		{"variable is not read", `R="Risk: item 5 (go.mod)"; echo "$R" && ` + commit, "no risk declaration"},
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
	cmd := "cat <<EOF\nRisk: item 2 (guard)\nEOF\n" + `echo "Risk: none" && git commit -m "feat: a"`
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
	for _, cmd := range []string{
		`echo "Risk: item 2 (t)" && git commit -F /dev/null`,
		`echo "Risk: item 1 (t)" && git commit -m "feat: session"`,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, onDefaultBranch) {
			t.Errorf("%s on main: %q", cmd, got)
		}
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 3 (shared)" && git commit -m "feat: session"`, ""); strings.Contains(got, onDefaultBranch) {
		t.Errorf("echoed item 3 on main: %q", got)
	}
}

func TestASkipUnderAnEchoedItemSixPasses(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a_test.go", "func skipSlow(t *testing.T) { "+skipCall+" }\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 6 (needs a network)" && git commit -m "test: a"`, ""); got != "" {
		t.Errorf("a skip under an echoed item 6: %q", got)
	}
	for _, marker := range []string{`echo "Risk: item 5 (deps)"`, `echo "Risk: none"`} {
		if got := runPreToolUseBash(t, repo, marker+` && git commit -m "test: a"`, ""); !strings.Contains(got, "a_test.go:1") {
			t.Errorf("%s covers the skip: %q", marker, got)
		}
	}
}

func TestPostCheckTakesTheBoundDeclarationOfAnUnreadMessage(t *testing.T) {
	for _, c := range []struct{ marker, file, want string }{
		{`echo "Risk: item 5 (go.mod)"`, "go.mod", ""},
		{`echo "Risk: none"`, "go.mod", "item 5 (dependency manifest: go.mod)"},
		{`echo "Risk: item 2 (x)"`, "go.mod", "item 5 (dependency manifest: go.mod)"},
		{`echo "Risk: none"`, "a.go", ""},
	} {
		repo := repoOnBranch(t, "feat/demo")
		msg := filepath.Join(t.TempDir(), "msg.txt")
		if err := os.WriteFile(msg, []byte("feat: add the module\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		stage(t, repo, c.file, "module x\n")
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
		{`echo "Risk: item 2 (guard)" && git commit -m "feat: a" && git push origin HEAD:main`, true},
		{`git commit -m "feat: a"; echo "Risk: item 5 (deps)"; git push origin HEAD:main`, true},
		{`echo "Risk: none" && git commit -m "feat: a" && git push origin HEAD:main`, false},
		{`echo "Risk: item 2 (guard)" && git commit -m "feat: a"`, false},
		{`git push origin HEAD:main; echo "Risk: item 3 (g)" && git commit -m "feat: a"`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && git -C . push origin HEAD:main`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && sh -c "git push origin HEAD:main"`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && env git push origin HEAD:main`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && { git push origin HEAD:main; }`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && if true; then git push origin HEAD:main; fi`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && time git push origin HEAD:main`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && /usr/bin/git push origin HEAD:main`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && ! git push origin HEAD:main`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && nohup git push origin HEAD:main`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && while false; do git push origin HEAD:main; done`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && time -p git push origin HEAD:main`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && builtin git push origin HEAD:main`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && /opt/homebrew/bin/git push origin HEAD:main`, true},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && echo push`, false},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && git log --grep push`, false},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && git -c alias.p=log p push`, false},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && { echo push; }`, false},
		{`echo "Risk: item 3 (g)" && git commit -m "feat: a" && /usr/bin/gitk push`, false},
		{`echo "Risk: none" && git commit -m "feat: a" && { git push origin HEAD:main; }`, false},
		{`echo "Risk: none" && git commit -m "feat: a" && /usr/bin/git push origin HEAD:main`, false},
	} {
		repo := repoOnBranch(t, "feat/demo")
		stage(t, repo, "a.go", "package x\n")
		got := runPreToolUseBash(t, repo, c.cmd, "")
		if strings.Contains(got, sameCommand) != c.denied {
			t.Errorf("%s: %q", c.cmd, got)
		}
	}
}

func TestAnEchoTheHookCannotReadDeclaresNothing(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "go.mod", "module x\n")
	for _, marker := range []string{
		`printf "Risk: item 5\n"`,
		`echo "Risk: item $N"`,
		`echo "Risk: item 7 (x)"`,
		`echo "Risk: item 0"`,
		`echo "Risk:"`,
		`R="Risk: item 5"; echo $R`,
		`echo "Riesgo: item 5"`,
	} {
		if decision, reason := preBash(t, repo, marker+` && git commit -m "feat: a"`, "toolu_u", nil); decision != "deny" {
			t.Errorf("%s: %q %q", marker, decision, reason)
		}
	}
}
