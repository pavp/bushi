package risk

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestDeclared(t *testing.T) {
	tests := []struct {
		msg   string
		items []int
		found bool
	}{
		{"Done.\n\nRisk: none", nil, true},
		{"Riesgo: ninguno", nil, true},
		{"- `Riesgo: ninguno`", nil, true},
		{"1. `Riesgo: seguridad [R2] (toca auth)`", []int{2}, true},
		{"Riesgo: seguridad [R2], instalación [R5] (escribe permissions.defaultMode)", []int{2, 5}, true},
		{"**Risk:** security [R2] (guard)", []int{2}, true},
		{"- **Risque :** sécurité [R2] (modifie le guard)", []int{2}, true},
		{"Risiko: Sicherheit R2 (ohne Klammern)", []int{2}, true},
		{"Riesgo：seguridad [R2]", []int{2}, true},
		{"Riesgo: seguridad [R2] (toca auth), entrega [R5] (go.mod)", []int{2, 5}, true},
		{"Risk: shared contract [R3] (parse() now reads R5)", []int{3}, true},
		{"Riesgo: ninguno, 2 archivos y R12 no cuentan", nil, true},
		{"Risk: item 5 (installer: changes settings.json)", nil, true},
		{"Riesgo: seguridad [R2]\nmás texto\nRiesgo: ninguno", nil, true},
		{"El riesgo: bajo, dicho en prosa.", nil, false},
		{"No risk line here; R5 mentioned in prose.", nil, false},
		{"Fixed the typo. Risk: none, the script stands alone.", nil, true},
		{"* **Risiko:** R1", []int{1}, true},
		{"> Risco: dados [R1]", []int{1}, true},
		{"Risk：security [R2]", []int{2}, true},
		{"1. Riesgo: seguridad [R2]", []int{2}, true},
		{"## Riesgo: seguridad [R2]", []int{2}, true},
		{"Texto Riesgo: R2 a mitad de línea", nil, false},
		{"Riesgo: ninguno (cambia parse() por #2)", nil, true},
		{"Riesgo: PR2, R12, r2, R7", nil, true},
		{"Riesgo: [R2][R5]", []int{2, 5}, true},
		{"Riesgo: R2 (x) R5", []int{2, 5}, true},
		{"Riesgo: ninguno\nmás\nRiesgo: seguridad [R2]", []int{2}, true},
		{"Risk: items 1 and 5", nil, true},
		{"2) Riesgo: R2", []int{2}, true},
		{"### **Riesgo:** R2", []int{2}, true},
		{"1. **Riesgo:** R2", []int{2}, true},
		{"- 1. Risiko: R1", []int{1}, true},
		{"## El riesgo: R2", nil, false},
		{"## Notas sobre Riesgo: R2", nil, false},
		{"3. El riesgo: R5 de prosa", nil, false},
		{"2024 Riesgo: R2", nil, false},
		{"1.5 Riesgo: R2", nil, false},
		{"1. Riesgos: R2", nil, false},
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

func TestFingerprintSeesAnEditThatKeepsTheLineCounts(t *testing.T) {
	dir := fingerprintRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "t.go"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "t.go")
	git(t, dir, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "-m", "t")
	if err := os.WriteFile(filepath.Join(dir, "t.go"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := Fingerprint(dir, "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "t.go"), []byte("six\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(2 * time.Second)
	os.Chtimes(filepath.Join(dir, "t.go"), later, later)
	if b, _ := Fingerprint(dir, "HEAD~1"); b == a {
		t.Error("an edit that keeps the line counts did not change the fingerprint")
	}
}

func TestFingerprintDoesNotReadUntrackedContents(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads unreadable files")
	}
	dir := fingerprintRepo(t)
	secret := filepath.Join(dir, "unreadable.bin")
	if err := os.WriteFile(secret, []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}
	a, err := Fingerprint(dir, "HEAD")
	if err != nil {
		t.Fatalf("an unreadable untracked file failed the fingerprint: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.go"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, _ := Fingerprint(dir, "HEAD"); b == a {
		t.Error("a new untracked file did not change the fingerprint")
	}
}

func fingerprintRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "base")
	return dir
}

// A repository with a commit reads HEAD as `git rev-parse HEAD` prints it, so the fingerprints Stop stored
// before the unborn case was handled still match.
func TestFingerprintUnchangedOnABornHEAD(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "a")
	head, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(head)
	got, err := Fingerprint(dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if want := hex.EncodeToString(sum[:]); got != want {
		t.Errorf("Fingerprint of a clean born repository = %s, want the hash of rev-parse HEAD alone (%s)", got, want)
	}
}
