package opencode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
)

// installed is an OpenCode install as Bushi leaves it, whose plugin has started.
func installed(t *testing.T) Adapter {
	t.Helper()
	a := Adapter{Dir: t.TempDir(), Version: func(context.Context) (string, error) { return "opencode v2.6.7\n", nil }}
	bushi := filepath.Join(t.TempDir(), "bushi")
	put(t, bushi, "")
	if err := os.Chmod(bushi, 0o755); err != nil {
		t.Fatal(err)
	}
	state, err := content.Desired(content.DefaultThresholds, a.Features())
	if err != nil {
		t.Fatal(err)
	}
	files, err := a.Render(state, bushi)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		put(t, f.File, string(f.Content))
	}
	started(t, a, a.pluginDigest(), "2.6.7")
	return a
}

func started(t *testing.T, a Adapter, digest, version string) {
	t.Helper()
	put(t, filepath.Join(a.Dir, "bushi", "plugin-started.json"), `{"plugin":"`+digest+`","opencode":"`+version+`"}`)
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func findingOf(t *testing.T, a Adapter, id string, consumer check.Consumer) (check.Finding, bool) {
	t.Helper()
	var got []check.Finding
	for _, f := range check.For(a.RuntimeChecks("/opt/bin/bushi"), consumer) {
		if f.ID == id {
			got = append(got, f)
		}
	}
	if len(got) > 1 {
		t.Fatalf("%d %s findings: %+v", len(got), id, got)
	}
	if len(got) == 0 {
		return check.Finding{}, false
	}
	return got[0], true
}

func TestAStartedInstallPassesEveryCheck(t *testing.T) {
	a := installed(t)
	for _, id := range []string{"opencode-version", "opencode-plugin", "opencode-bushi-binary", "opencode-plugin-started"} {
		if f, ok := findingOf(t, a, id, check.Doctor); !ok || f.Level != check.OK || f.Remedy != "" {
			t.Errorf("%s = %+v, want ok", id, f)
		}
	}
	if warns := check.For(a.RuntimeChecks("/opt/bin/bushi"), check.Install); len(warns) != 0 {
		t.Errorf("install would warn: %+v", warns)
	}
}

func TestDoctorReportsAVersionOutOfRange(t *testing.T) {
	for _, tt := range []struct {
		name, out string
		err       error
		level     check.Level
		want      []string
	}{
		{"missing", "", errors.New("not found"), check.Fail, []string{"not found", "npm install -g @opencode/cli@latest"}},
		{"too old", "opencode v2.5.9", nil, check.Fail, []string{"2.5.9", MinVersion}},
		{"the line before", "opencode v2.6.7", nil, check.OK, nil},
		{"a later patch", "opencode v2.7.99", nil, check.OK, nil},
		{"a later minor", "opencode v2.8.0", nil, check.Warn, []string{"2.8.0", "2.7"}},
		{"a later major", "opencode v3.0.0", nil, check.Warn, []string{"3.0.0", "2.7"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := installed(t)
			a.Version = func(context.Context) (string, error) { return tt.out, tt.err }
			f, _ := findingOf(t, a, "opencode-version", check.Doctor)
			if f.Level != tt.level || strings.Contains(f.Text(), "this install") {
				t.Errorf("finding = %+v, want %s and no word of an install", f, tt.level)
			}
			for _, want := range tt.want {
				if !strings.Contains(f.Text(), want) {
					t.Errorf("%q lacks %q", f.Text(), want)
				}
			}
			if _, warns := findingOf(t, a, "opencode-version", check.Install); warns != (tt.level == check.Warn) {
				t.Errorf("install warns = %v; it refuses what doctor fails and warns of the rest", warns)
			}
		})
	}
}

func TestDoctorReportsAPluginThatCannotDoItsPart(t *testing.T) {
	for _, tt := range []struct {
		name, id string
		breakIt  func(t *testing.T, plugin string)
		level    check.Level
		want     string
		edited   bool
	}{
		{"missing", "opencode-plugin", func(t *testing.T, dir string) { remove(t, filepath.Join(dir, "index.js")) }, check.Fail, "missing", false},
		{"missing TUI plugin", "opencode-plugin", func(t *testing.T, dir string) { remove(t, filepath.Join(dir, "tui.js")) }, check.Fail, "missing", false},
		{"without a file it reads", "opencode-plugin", func(t *testing.T, dir string) { remove(t, filepath.Join(dir, "instructions.md")) }, check.Fail, "instructions.md", false},
		{"changed", "opencode-plugin", func(t *testing.T, dir string) { put(t, filepath.Join(dir, "index.js"), "export default {}") }, check.Warn, "differs", true},
		{"unreadable settings", "opencode-bushi-binary", func(t *testing.T, dir string) { put(t, filepath.Join(dir, "settings.json"), "{") }, check.Fail, "settings.json", true},
		{"a bushi that is gone", "opencode-bushi-binary", func(t *testing.T, dir string) { put(t, filepath.Join(dir, "settings.json"), `{"bin":"/no/bushi"}`) }, check.Fail, "/no/bushi", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := installed(t)
			tt.breakIt(t, filepath.Join(a.Dir, "plugins", "bushi"))
			f, _ := findingOf(t, a, tt.id, check.Doctor)
			if f.Level != tt.level || !strings.Contains(f.Message, tt.want) || !strings.Contains(f.Remedy, "bushi install --runtime opencode") || strings.Contains(f.Remedy, "if you changed that file, delete it first") != tt.edited {
				t.Errorf("finding = %+v, want %s naming %q", f, tt.level, tt.want)
			}
		})
	}
}

func TestDoctorSaysWhetherThisPluginHasStarted(t *testing.T) {
	for _, tt := range []struct {
		name  string
		setup func(t *testing.T, a Adapter)
	}{
		{"never", func(t *testing.T, a Adapter) { remove(t, filepath.Join(a.Dir, "bushi", "plugin-started.json")) }},
		{"with older instructions", func(t *testing.T, a Adapter) { started(t, a, manifest.HashBytes([]byte(plugin)), "2.6.7") }},
		{"another plugin did", func(t *testing.T, a Adapter) { started(t, a, "0000", "2.6.7") }},
		{"under another OpenCode", func(t *testing.T, a Adapter) { started(t, a, a.pluginDigest(), "2.6.1") }},
		{"an unreadable record", func(t *testing.T, a Adapter) { put(t, filepath.Join(a.Dir, "bushi", "plugin-started.json"), "{") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := installed(t)
			tt.setup(t, a)
			f, _ := findingOf(t, a, "opencode-plugin-started", check.Doctor)
			if f.Level != check.Warn || !strings.Contains(f.Message, "has not started") || !strings.Contains(f.Remedy, "open OpenCode") || !strings.Contains(f.Remedy, "opencode service restart, which ends the sessions running in it") {
				t.Errorf("finding = %+v, want a warning that says how to start it", f)
			}
		})
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}
