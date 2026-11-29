package claude

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

func ancestorMemory(t *testing.T, a Adapter) check.Finding {
	t.Helper()
	for _, f := range a.RuntimeChecks("/opt/bin/bushi") {
		if f.ID == "ancestor-memory" {
			return f
		}
	}
	t.Fatal("no ancestor-memory finding")
	return check.Finding{}
}

func homeWithMemory(t *testing.T) (home, cfg, cwd string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg, cwd = filepath.Join(home, ".claude-bushi"), filepath.Join(home, "dev", "project")
	for _, d := range []string{filepath.Join(home, ".claude"), cfg, cwd} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(filepath.Join(home, ".claude", "CLAUDE.md"), []byte("default instance\n"), 0o644)
	os.WriteFile(filepath.Join(home, "AGENTS.md"), []byte("agents\n"), 0o644)
	return home, cfg, cwd
}

func TestAncestorMemoryReportsHomeFilesWithTheRemedy(t *testing.T) {
	home, cfg, cwd := homeWithMemory(t)
	f := ancestorMemory(t, Adapter{Root: Root{Dir: cfg}, Home: home, Cwd: cwd})
	files := []string{filepath.Join(home, ".claude", "CLAUDE.md"), filepath.Join(home, "AGENTS.md")}
	if f.Level != check.Warn || !slices.Contains(f.Consumers, check.Install) || !slices.Contains(f.Consumers, check.Doctor) {
		t.Errorf("finding = %+v, want a warning for install and doctor", f)
	}
	want := "Claude Code loads " + strings.Join(files, ", ") + " as project memory in every project under " + home + ", mixing another setup's instructions into this config directory's sessions"
	if f.Message != want {
		t.Errorf("message = %q\nwant      %q", f.Message, want)
	}
	if remedy := "add them to claudeMdExcludes in " + filepath.Join(cfg, "settings.json") + `: "claudeMdExcludes": ["` + files[0] + `","` + files[1] + `"]`; f.Remedy != remedy {
		t.Errorf("remedy = %q\nwant     %q", f.Remedy, remedy)
	}
}

func TestAncestorMemoryIsOKOnceExcluded(t *testing.T) {
	home, cfg, cwd := homeWithMemory(t)
	os.WriteFile(filepath.Join(cfg, "settings.json"), []byte(`{"claudeMdExcludes": ["`+filepath.Join(home, ".claude", "*.md")+`", "`+filepath.Join(home, "AGENTS.md")+`"]}`), 0o644)
	if f := ancestorMemory(t, Adapter{Root: Root{Dir: cfg}, Home: home, Cwd: cwd}); f.Level != check.OK {
		t.Errorf("finding = %+v, want OK", f)
	}
}

func TestAncestorMemoryIsOKForTheDefaultConfigDirOrOutsideHome(t *testing.T) {
	home, cfg, cwd := homeWithMemory(t)
	for name, a := range map[string]Adapter{
		"default config dir": {Root: Root{Dir: filepath.Join(home, ".claude")}, Home: home, Cwd: cwd},
		"outside home":       {Root: Root{Dir: cfg}, Home: home, Cwd: t.TempDir()},
	} {
		if f := ancestorMemory(t, a); f.Level != check.OK {
			t.Errorf("%s: finding = %+v, want OK", name, f)
		}
	}
}
