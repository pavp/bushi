package risk

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestDeclared(t *testing.T) {
	tests := []struct {
		msg   string
		items []int
		found bool
	}{
		{"Done.\n\nRisk: none", nil, true},
		{"Risk: item 5 (installer: changes settings.json)", []int{5}, true},
		{"**Risk:** items 1 and 5 (migration 2024_01, CI)", []int{1, 5}, true},
		{"Risk: item 2 (auth), item 3 (shared parser used by 4 commands)", []int{2, 3}, true},
		{"Risk: item 1\nlater text\nRisk: none", nil, true},
		{"No risk line here; item 5 mentioned in prose.", nil, false},
		{"Fixed the typo. Risk: none, the script stands alone.", nil, true},
		{"Updated go.mod (Risk: item 5, dependency manifest).", []int{5}, true},
	}
	for _, tt := range tests {
		items, found := Declared(tt.msg)
		if found != tt.found || !slices.Equal(items, tt.items) {
			t.Errorf("Declared(%q) = %v, %v; want %v, %v", tt.msg, items, found, tt.items, tt.found)
		}
	}
}

func TestMissing(t *testing.T) {
	raised := []Finding{{Item: 5, Path: "go.mod"}, {Item: 1, Path: "db/migrations/1.sql"}, {Item: 5, Path: ".github/workflows/ci.yml"}}
	if got := Missing(raised, []int{5}); !slices.Equal(got, []int{1}) {
		t.Errorf("Missing = %v, want [1]", got)
	}
	if got := Missing(raised, []int{1, 5}); len(got) != 0 {
		t.Errorf("Missing = %v, want none", got)
	}
}

func TestFingerprintChangesOnlyWithTheWork(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "base"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	a, err := Fingerprint(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := Fingerprint(dir, "HEAD"); b != a {
		t.Error("fingerprint changed without any change")
	}
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := Fingerprint(dir, "HEAD")
	if b == a {
		t.Error("an untracked file did not change the fingerprint")
	}
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("x\ny\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if c, _ := Fingerprint(dir, "HEAD"); c == b {
		t.Error("editing an untracked file did not change the fingerprint")
	}
}
