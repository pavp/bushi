package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/manifest"
)

func findingsByID(fs []check.Finding, id string) []check.Finding {
	var out []check.Finding
	for _, f := range fs {
		if f.ID == id {
			out = append(out, f)
		}
	}
	return out
}

func wantOne(t *testing.T, fs []check.Finding, id string, level check.Level, text string) {
	t.Helper()
	got := findingsByID(fs, id)
	for _, f := range got {
		if f.Level == level && strings.Contains(f.Text(), text) {
			return
		}
	}
	t.Errorf("no %s %s finding mentioning %q in %+v", level, id, text, got)
}

func installed(t *testing.T) Options {
	t.Helper()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	return opts
}

func TestCheckOnACleanInstallIsAllOK(t *testing.T) {
	opts := installed(t)
	got := Check(opts.Adapter, opts.BushiPath)
	for _, id := range []string{"manifest", "config", "install-pending", "install-skew", "artifacts"} {
		if fs := findingsByID(got, id); len(fs) != 1 || fs[0].Level != check.OK {
			t.Errorf("%s = %+v, want one ok", id, fs)
		}
	}
	for _, f := range got {
		if len(f.Consumers) != 1 || f.Consumers[0] != check.Doctor {
			t.Errorf("%s is not tagged for doctor only: %v", f.ID, f.Consumers)
		}
	}
}

func TestCheckWritesNothing(t *testing.T) {
	opts := setup(t)
	before := snapshot(t, opts.Adapter.ConfigDir())
	Check(opts.Adapter, opts.BushiPath)
	if after := snapshot(t, opts.Adapter.ConfigDir()); after != before {
		t.Errorf("Check changed the config directory:\nbefore %s\nafter  %s", before, after)
	}
}

func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		data, _ := os.ReadFile(p)
		b.WriteString(p + " " + info.Mode().String() + " " + manifest.HashBytes(data) + "\n")
		return nil
	})
	return b.String()
}

func TestCheckReportsNotInstalled(t *testing.T) {
	opts := setup(t)
	got := Check(opts.Adapter, opts.BushiPath)
	wantOne(t, got, "manifest", check.Fail, "Bushi is not installed in "+opts.Adapter.ConfigDir())
	wantOne(t, got, "manifest", check.Fail, "bushi install")
	if len(findingsByID(got, "artifacts")) != 0 {
		t.Errorf("artifacts reported without an install: %+v", findingsByID(got, "artifacts"))
	}
}

func TestCheckListsBushiArtifactsWithoutAManifest(t *testing.T) {
	for _, corrupt := range []bool{false, true} {
		opts := installed(t)
		path := manifest.Path(opts.Adapter.ConfigDir())
		if corrupt {
			os.WriteFile(path, []byte("{not json"), 0o600)
		} else {
			os.Remove(path)
		}
		got := Check(opts.Adapter, opts.BushiPath)
		wantOne(t, got, "manifest", check.Fail, filepath.Join(opts.Adapter.ConfigDir(), "output-styles", "bushi.md"))
		wantOne(t, got, "manifest", check.Fail, "remove")
	}
}

func TestCheckReportsANewerManifest(t *testing.T) {
	opts := installed(t)
	os.WriteFile(manifest.Path(opts.Adapter.ConfigDir()), []byte(`{"schema": 99, "artifacts": []}`), 0o600)
	wantOne(t, Check(opts.Adapter, opts.BushiPath), "manifest", check.Fail, "upgrade bushi")
}

func TestCheckReportsArtifactStates(t *testing.T) {
	opts := installed(t)
	dir := opts.Adapter.ConfigDir()
	os.Remove(filepath.Join(dir, "agents", "bushi-writer.md"))
	os.WriteFile(filepath.Join(dir, "output-styles", "bushi.md"), []byte("edited by hand"), 0o644)
	got := Check(opts.Adapter, opts.BushiPath)
	wantOne(t, got, "artifacts", check.Fail, "agent.bushi-writer")
	wantOne(t, got, "artifacts", check.Fail, "missing")
	wantOne(t, got, "artifacts", check.Warn, "output-style")
	wantOne(t, got, "artifacts", check.Warn, "changed by hand")
}

func TestCheckFailsOnARemovedAskRule(t *testing.T) {
	opts := installed(t)
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	data, _ := os.ReadFile(settings)
	os.WriteFile(settings, []byte(strings.Replace(string(data), `"Bash(git push *)",`, "", 1)), 0o644)
	wantOne(t, Check(opts.Adapter, opts.BushiPath), "artifacts", check.Fail, "settings.permissions.ask.Bash(git push *)")
}

func TestCheckReportsMalformedFilesAsFails(t *testing.T) {
	opts := installed(t)
	dir := opts.Adapter.ConfigDir()
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{broken"), 0o644)
	wantOne(t, Check(opts.Adapter, opts.BushiPath), "artifacts", check.Fail, filepath.Join(dir, "settings.json"))

	opts = installed(t)
	os.WriteFile(filepath.Join(opts.Adapter.ConfigDir(), "bushi", "config.json"), []byte("{broken"), 0o600)
	got := Check(opts.Adapter, opts.BushiPath)
	wantOne(t, got, "config", check.Fail, "config.json")
	wantOne(t, got, "artifacts", check.Warn, "not checked")
}

func TestCheckReportsTheHookPath(t *testing.T) {
	bin := t.TempDir()
	oldPath, newPath := filepath.Join(bin, "old", "bushi"), filepath.Join(bin, "new", "bushi")
	for _, p := range []string{oldPath, newPath} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755)
	}
	opts := setup(t)
	opts.BushiPath = oldPath
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	ok := Check(opts.Adapter, oldPath)
	wantOne(t, ok, "hook-path", check.OK, "settings.hooks.SessionStart runs "+oldPath)
	wantOne(t, ok, "hook-path", check.OK, "settings.hooks.PostToolUse runs "+oldPath)

	got := Check(opts.Adapter, newPath)
	wantOne(t, got, "hook-path", check.Warn, oldPath)
	wantOne(t, got, "hook-path", check.Warn, "bushi install")
	for _, f := range findingsByID(got, "artifacts") {
		if strings.Contains(f.Message, "settings.hooks.SessionStart") {
			t.Errorf("a moved hook was also reported as an artifact: %+v", f)
		}
	}

	os.Remove(oldPath)
	moved := Check(opts.Adapter, newPath)
	wantOne(t, moved, "hook-path", check.Fail, "settings.hooks.SessionStart runs "+oldPath+", which does not exist")
	wantOne(t, moved, "hook-path", check.Fail, "settings.hooks.PostToolUse runs "+oldPath+", which does not exist")
}

func TestCheckReportsAnInterruptedInstallAndSkew(t *testing.T) {
	opts := installed(t)
	m, err := manifest.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	m.Pending = m.Artifacts[:1]
	m.Digest = ""
	if err := manifest.Save(opts.Adapter.ConfigDir(), m); err != nil {
		t.Fatal(err)
	}
	got := Check(opts.Adapter, opts.BushiPath)
	wantOne(t, got, "install-pending", check.Warn, "interrupted or is still running")
	wantOne(t, got, "install-skew", check.Warn, "bushi install")
}
