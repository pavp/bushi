package taskdoc

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func repoOnFeature(t *testing.T, branch string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "a"}, {"switch", "-q", "-c", branch}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

func TestBackupAndMissingDocuments(t *testing.T) {
	repo := repoOnFeature(t, "feat/x")
	doc := filepath.Join(repo, Dir, "x.md")
	src := []byte("---\ntask: x\nbranch: feat/x\n---\n")
	if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, src, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Backup(repo, doc, src); err != nil {
		t.Fatal(err)
	}
	copyPath, err := BackupPath(repo, doc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(copyPath, filepath.Join(".git", "bushi", "tasks", "x.md")) {
		t.Errorf("copy at %s, want under the git common dir", copyPath)
	}
	if got, _ := os.ReadFile(copyPath); string(got) != string(src) {
		t.Errorf("copy = %q", got)
	}
	if m := MissingWithCopy(repo, "feat/x-2-y"); len(m) != 0 {
		t.Errorf("reported a present document as missing: %v", m)
	}
	if err := os.RemoveAll(filepath.Join(repo, ".bushi")); err != nil {
		t.Fatal(err)
	}
	m := MissingWithCopy(repo, "feat/x-2-y")
	if len(m) != 1 || m[0].Doc != doc || m[0].Copy != copyPath {
		t.Errorf("MissingWithCopy = %+v", m)
	}
	if m := MissingWithCopy(repo, "feat/other"); len(m) != 0 {
		t.Errorf("reported another branch's copy: %v", m)
	}
}
