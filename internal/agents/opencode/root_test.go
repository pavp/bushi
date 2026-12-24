package opencode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveDirReadsTheVariablesInOpenCodesOrder(t *testing.T) {
	real := func(path string) string {
		out, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	home, xdg, custom := t.TempDir(), t.TempDir(), t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(custom, link); err != nil {
		t.Fatal(err)
	}
	dotfiles := t.TempDir()
	linked := t.TempDir()
	if err := os.Symlink(dotfiles, filepath.Join(linked, "opencode")); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"home by default", nil, filepath.Join(real(home), ".config", "opencode")},
		{"XDG_CONFIG_HOME before home", map[string]string{"XDG_CONFIG_HOME": xdg}, filepath.Join(real(xdg), "opencode")},
		{"OPENCODE_CONFIG_DIR before all", map[string]string{"OPENCODE_CONFIG_DIR": custom, "XDG_CONFIG_HOME": xdg}, real(custom)},
		{"a linked directory resolves to its target", map[string]string{"OPENCODE_CONFIG_DIR": link}, real(custom)},
		{"a linked opencode directory resolves too", map[string]string{"XDG_CONFIG_HOME": linked}, real(dotfiles)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveDir(func(k string) string { return tt.env[k] }, home)
			if err != nil || got != tt.want {
				t.Errorf("ResolveDir = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestResolveDirNeedsAHomeWithoutTheVariables(t *testing.T) {
	_, err := ResolveDir(func(string) string { return "" }, "")
	if err == nil || !strings.Contains(err.Error(), "OPENCODE_CONFIG_DIR") {
		t.Errorf("err = %v, want one naming OPENCODE_CONFIG_DIR", err)
	}
}
