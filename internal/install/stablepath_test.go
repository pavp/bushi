package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReinstallFromTheStablePathReplacesTheResolvedHook(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	resolved, stable := "/opt/homebrew/Cellar/bushi/1.0.0/bin/bushi", "/opt/homebrew/bin/bushi"
	opts.BushiPath = resolved
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.BushiPath = stable
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(opts.Adapter.ConfigDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if strings.Contains(s, resolved) {
		t.Errorf("the resolved hook path is still in settings.json:\n%s", s)
	}
	if n := strings.Count(s, stable+" hook session-start"); n != 1 {
		t.Errorf("SessionStart hooks on the stable path = %d, want 1:\n%s", n, s)
	}
}
