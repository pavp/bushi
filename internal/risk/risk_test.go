package risk

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pavp/bushi/internal/content"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		path  string
		item  int
		class string
	}{
		{"db/migrations/0003_add_index.sql", content.RiskData, "migration"},
		{"db/migrate/20261128_users.rb", content.RiskData, "migration"},
		{"internal/auth/token.go", content.RiskSecurity, "auth"},
		{"src/permissions.ts", content.RiskSecurity, "auth"},
		{"app/oauth_callback.py", content.RiskSecurity, "auth"},
		{".github/workflows/ci.yml", content.RiskDelivery, "CI"},
		{".gitlab-ci.yml", content.RiskDelivery, "CI"},
		{"go.mod", content.RiskDelivery, "dependency manifest"},
		{"web/package-lock.json", content.RiskDelivery, "dependency manifest"},
		{"requirements-dev.txt", content.RiskDelivery, "dependency manifest"},
		{"security/allowlist.txt", content.RiskSecurity, "auth"},
		{"docs/auth.html", content.RiskSecurity, "auth"},
		{"internal/auth/CLAUDE.md", content.RiskSecurity, "auth"},
		{"auth/GEMINI.md", content.RiskSecurity, "auth"},
		{"skills/security/SKILL.md", content.RiskSecurity, "auth"},
		{"agents/security.md", content.RiskSecurity, "auth"},
		{".claude/commands/permissions.md", content.RiskSecurity, "auth"},
		{"templates/auth.md.tmpl", content.RiskSecurity, "auth"},
		{".opencode/agent/security.md", content.RiskSecurity, "auth"},
		{".opencode/command/auth.md", content.RiskSecurity, "auth"},
		{".windsurf/rules/security.md", content.RiskSecurity, "auth"},
		{".clinerules/security.md", content.RiskSecurity, "auth"},
		{"auth/AGENTS.override.md", content.RiskSecurity, "auth"},
		{"auth/review.prompt.md", content.RiskSecurity, "auth"},
		{".github/workflows/triage.md", content.RiskDelivery, "CI"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			got := Classify([]string{tt.path})
			if len(got) != 1 || got[0].Item != tt.item || got[0].Class != tt.class || got[0].Path != tt.path {
				t.Errorf("Classify(%q) = %+v, want item %d %s", tt.path, got, tt.item, tt.class)
			}
		})
	}
}

func TestClassifyLeavesOrdinaryPathsAlone(t *testing.T) {
	for _, p := range []string{"internal/render/text.go", "docs/authoring.md", "cmd/main.go", "README.md", "migrations.md",
		"SECURITY.md", "docs/permissions.md", "docs/auth-guide.md", "docs/security/README.markdown", "docs/migrations/2026.rst", "internal/auth/notes.adoc"} {
		if got := Classify([]string{p}); len(got) != 0 {
			t.Errorf("Classify(%q) = %+v, want none", p, got)
		}
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func TestChangedPathsCoversCommittedStagedUnstagedAndUntracked(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	write := func(p string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "init", "-q", "-b", "main")
	write("base.txt")
	write("edited.txt")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	write("committed.txt")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "change")
	write("staged.txt")
	git(t, dir, "add", "staged.txt")
	if err := os.WriteFile(filepath.Join(dir, "edited.txt"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	write("db/migrations/new.sql")
	got, err := ChangedPaths(dir, "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"committed.txt", "staged.txt", "edited.txt", "db/migrations/new.sql"} {
		if !slices.Contains(got, want) {
			t.Errorf("ChangedPaths = %v, lacks %s", got, want)
		}
	}
	if slices.Contains(got, "base.txt") {
		t.Errorf("ChangedPaths = %v, includes an unchanged file", got)
	}
}
