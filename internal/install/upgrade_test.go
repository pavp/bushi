package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/manifest"
)

const skeletonStyle = "---\nname: Bushi\ndescription: Bushi working instructions\n---\n\n# Bushi\n\nWalking skeleton: the working instructions are not written yet.\n"

// simulateSkeletonInstall rewrites a fresh install into what the walking-skeleton release left on disk.
func simulateSkeletonInstall(t *testing.T, opts Options) {
	t.Helper()
	dir := opts.Root.Dir
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var kept []manifest.Entry
	for _, e := range m.Artifacts {
		switch e.ID {
		case "agent.bushi-writer":
			os.Remove(e.File)
			continue
		case "output-style":
			os.WriteFile(e.File, []byte(skeletonStyle), 0o644)
			e.Hash = manifest.HashBytes([]byte(skeletonStyle))
		}
		kept = append(kept, e)
	}
	m.Artifacts = kept
	if err := manifest.Save(dir, m); err != nil {
		t.Fatal(err)
	}
}

func TestUpgradeFromSkeletonReplacesStyleAndAddsWriter(t *testing.T) {
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	simulateSkeletonInstall(t, opts)
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	dir := opts.Root.Dir
	if style := read(t, filepath.Join(dir, "output-styles", "bushi.md")); bytes.Contains(style, []byte("Walking skeleton")) {
		t.Error("skeleton output style was not replaced")
	}
	if _, err := os.Stat(filepath.Join(dir, "agents", "bushi-writer.md")); err != nil {
		t.Errorf("writer not installed: %v", err)
	}
	for _, want := range []string{"update", "output-style", "create", "agent.bushi-writer"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("upgrade report lacks %q:\n%s", want, out)
		}
	}
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Artifacts) != 5 {
		t.Errorf("manifest has %d artifacts after upgrade, want 5", len(m.Artifacts))
	}

	opts.Out = &bytes.Buffer{}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"output-styles/bushi.md", "agents/bushi-writer.md", "agents/bushi-explorer.md", "bushi"} {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Errorf("%s left after uninstall", f)
		}
	}
	if got := read(t, filepath.Join(dir, "settings.json")); string(got) != fixtureSettings {
		t.Errorf("settings.json not restored:\n%s", got)
	}
}
