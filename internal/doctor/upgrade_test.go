package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

func findingByID(t *testing.T, fs []check.Finding, id string) check.Finding {
	t.Helper()
	for _, f := range fs {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("no %s finding in %+v", id, fs)
	return check.Finding{}
}

func notFound(string) (string, error) { return "", os.ErrNotExist }

func TestUpgradeMethodFinding(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "bushi")
	os.WriteFile(bin, []byte("x"), 0o755)
	f := findingByID(t, upgradeFindings(Upgrade{Version: "1.0.0", Resolved: bin, LookPath: notFound}), "upgrade-method")
	if f.Level != check.OK || !strings.Contains(f.Message, "release download") {
		t.Errorf("release: %+v", f)
	}
	f = findingByID(t, upgradeFindings(Upgrade{Version: "dev", Resolved: bin, LookPath: notFound}), "upgrade-method")
	if f.Level != check.Warn || !strings.Contains(f.Message, "development build") || f.Remedy == "" {
		t.Errorf("dev build: %+v", f)
	}
	dir := filepath.Dir(bin)
	os.Chmod(dir, 0o555)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	f = findingByID(t, upgradeFindings(Upgrade{Version: "1.0.0", Resolved: bin, LookPath: notFound}), "upgrade-method")
	if f.Level != check.Warn || !strings.Contains(f.Message, "cannot write") {
		t.Errorf("unwritable: %+v", f)
	}
}

func TestLeftoverNewFinding(t *testing.T) {
	dir := t.TempDir()
	bin, eng := filepath.Join(dir, "bushi"), filepath.Join(dir, "engram")
	os.WriteFile(bin, []byte("x"), 0o755)
	os.WriteFile(eng, []byte("x"), 0o755)
	u := Upgrade{Version: "1.0.0", Resolved: bin, LookPath: func(string) (string, error) { return eng, nil }}
	if f := findingByID(t, upgradeFindings(u), "upgrade-leftover"); f.Level != check.OK {
		t.Errorf("clean: %+v", f)
	}
	os.WriteFile(bin+".new", nil, 0o600)
	os.WriteFile(eng+".new", nil, 0o600)
	var warned []string
	for _, f := range upgradeFindings(u) {
		if f.ID == "upgrade-leftover" && f.Level == check.Warn {
			warned = append(warned, f.Message)
		}
	}
	if len(warned) != 2 || !strings.Contains(strings.Join(warned, "\n"), bin+".new") || !strings.Contains(strings.Join(warned, "\n"), eng+".new") {
		t.Errorf("leftovers: %v", warned)
	}
}

func TestLeftoverRemedyNamesWhatRemovesEachFile(t *testing.T) {
	dir := t.TempDir()
	bin, eng := filepath.Join(dir, "bushi"), filepath.Join(dir, "engram")
	for _, p := range []string{bin, eng, bin + ".new", eng + ".new"} {
		os.WriteFile(p, []byte("x"), 0o755)
	}
	realEng, _ := filepath.EvalSymlinks(eng)
	remedies := map[string]string{}
	for _, f := range upgradeFindings(Upgrade{Version: "1.0.0", Resolved: bin, LookPath: func(string) (string, error) { return eng, nil }}) {
		if f.ID == "upgrade-leftover" {
			remedies[strings.Fields(f.Message)[0]] = f.Remedy
		}
	}
	if remedies[bin+".new"] != "remove it, or run bushi upgrade, which removes it first" || remedies[realEng+".new"] != "remove it" {
		t.Errorf("remedies = %v", remedies)
	}
}
