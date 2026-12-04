package install

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/manifest"
)

func TestReinstallRemovesARetiredSkillWithItsDirectories(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	dir := opts.Adapter.ConfigDir()
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "skills", "bushi-old")
	for _, f := range []struct {
		path    string
		newDirs int
	}{{filepath.Join(old, "references", "x.md"), 2}, {filepath.Join(old, "SKILL.md"), 1}} {
		os.MkdirAll(filepath.Dir(f.path), 0o755)
		os.WriteFile(f.path, []byte("old"), 0o644)
		m.Artifacts = append(m.Artifacts, manifest.Entry{ID: "skill." + f.path, Kind: manifest.KindFile, File: f.path, Hash: manifest.HashBytes([]byte("old")), NewDirs: f.newDirs})
	}
	if err := manifest.Save(dir, m); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("retired skill directory %s left behind (%v)", old, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "skills", "bushi-slice-plan", "SKILL.md")); err != nil {
		t.Errorf("current skill removed with the retired one: %v", err)
	}
}
