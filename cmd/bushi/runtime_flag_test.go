package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/config"
)

func bushi(args ...string) (string, int) {
	var out bytes.Buffer
	code := run(args, &out, &out)
	return out.String(), code
}

// filesUnder is every path under dir with its content.
func filesUnder(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			got[p] = "dir"
			return err
		}
		data, err := os.ReadFile(p)
		got[p] = string(data)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestTheRuntimeFlagInstallsChecksAndUninstallsOpenCodeAlone(t *testing.T) {
	claudeDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	dir := fakeOpenCode(t)
	if out, code := bushi("uninstall", "--runtime", "opencode", "--yes"); code != 0 {
		t.Fatalf("uninstall exit %d: %s", code, out)
	}
	writeFile(t, filepath.Join(dir, "opencode.json"), "{}\n")
	writeFile(t, filepath.Join(dir, "agents", "mine.md"), "mine\n")
	before, claudeBefore := filesUnder(t, dir), filesUnder(t, claudeDir)

	out, code := bushi("install", "--runtime", "opencode", "--dry-run")
	if code != 0 || strings.Contains(out, "loads Bushi by itself") || !reflect.DeepEqual(filesUnder(t, dir), before) {
		t.Errorf("dry run exit %d changed the directory or says OpenCode loads it:\n%s", code, out)
	}
	out, code = bushi("install", "--runtime", "opencode")
	for _, want := range []string{"A running OpenCode loads Bushi by itself.", "bushi doctor --runtime opencode"} {
		if code != 0 || !strings.Contains(out, want) || strings.Contains(out, "experimental") {
			t.Errorf("install exit %d lacks %q or calls OpenCode experimental:\n%s", code, want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins", "bushi", "index.js")); err != nil {
		t.Error(err)
	}
	out, code = bushi("doctor", "--runtime", "opencode", "--offline")
	for _, want := range []string{"opencode-plugin", "has not started", "engram-plugin"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("doctor exit %d lacks %q:\n%s", code, want, out)
		}
	}
	if strings.Contains(out, "claude-version") {
		t.Errorf("doctor on OpenCode reports claude-version:\n%s", out)
	}
	settings := filepath.Join(dir, "plugins", "bushi", "settings.json")
	if got, _ := os.ReadFile(settings); !strings.Contains(string(got), `"engram":true`) {
		t.Errorf("settings.json = %s", got)
	}
	if out, code := bushi("install", "--runtime", "opencode", "--no-engram"); code != 0 {
		t.Errorf("--no-engram exit %d: %s", code, out)
	}
	if got, _ := os.ReadFile(settings); strings.Contains(string(got), "engram") {
		t.Errorf("settings.json after --no-engram = %s", got)
	}
	if s, err := operations.Status(); err != nil || s.Runtime != "claude-code" {
		t.Errorf("after doctor the commands act on %+v, %v; want Claude Code", s, err)
	}
	writeFile(t, filepath.Join(dir, "bushi", "plugin-started.json"), "{}")
	if out, code := bushi("uninstall", "--runtime", "opencode", "--yes"); code != 0 {
		t.Errorf("uninstall exit %d: %s", code, out)
	}
	if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
		t.Errorf("uninstall left %v, want %v", after, before)
	}
	if after := filesUnder(t, claudeDir); !reflect.DeepEqual(after, claudeBefore) {
		t.Errorf("the OpenCode commands changed Claude Code's directory to %v", after)
	}
}

func TestTheRuntimeFlagRefusesWhatItCannotDo(t *testing.T) {
	claudeDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	dir := fakeOpenCode(t)
	before := filesUnder(t, dir)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"install", "--runtime"}, "--runtime takes claude-code or opencode"},
		{[]string{"install", "--runtime", "pi"}, "--runtime takes claude-code or opencode"},
		{[]string{"doctor", "--runtime", "pi"}, "--runtime takes claude-code or opencode"},
		{[]string{"uninstall", "--yes", "--runtime", "pi"}, "--runtime takes claude-code or opencode"},
		{[]string{"doctor", "--runtime", "opencode", "--all"}, "--all already checks the installs of every runtime"},
		{[]string{"install", "--runtime", "opencode", "--permission-mode", "plan"}, "--permission-mode does nothing on OpenCode"},
	} {
		if out, code := bushi(tt.args...); code != 2 || !strings.Contains(out, tt.want) {
			t.Errorf("%v: exit %d, %s; want exit 2 and %q", tt.args, code, out, tt.want)
		}
	}
	if after := filesUnder(t, dir); !reflect.DeepEqual(after, before) {
		t.Error("a refused command changed OpenCode's directory")
	}
	if entries, _ := os.ReadDir(claudeDir); len(entries) != 0 {
		t.Errorf("a refused command wrote %v for Claude Code", entries)
	}
	if out, code := bushi("install", "--runtime", "claude-code", "--dry-run"); code != 0 || !strings.Contains(out, claudeDir) {
		t.Errorf("--runtime claude-code: exit %d, %s", code, out)
	}
}

func TestTheHelpNamesEveryInstallFlagOpenCodeTakes(t *testing.T) {
	out, _ := bushi("install", "--help")
	if got := strings.Join(strings.Fields(out), " "); !strings.Contains(got, "opencode, which needs OpenCode 2.6 or later and takes every flag but --permission-mode;") {
		t.Errorf("the help does not name them:\n%s", out)
	}
}

func TestAnOpenCodeInstallKeepsThePlanGateOptOut(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := fakeOpenCode(t)
	for _, args := range [][]string{{"install", "--runtime", "opencode", "--no-plan-gate"}, {"install", "--runtime", "opencode"}} {
		if out, code := bushi(args...); code != 0 {
			t.Fatalf("%v: exit %d, %s", args, code, out)
		}
		if cfg, err := config.LoadFor(dir, true); err != nil || !cfg.OptedOut(config.OptOutPlanGate) {
			t.Errorf("after %v the plan gate is not opted out: %v", args, err)
		}
	}
}

func TestAnInstallThatChangedNothingSaysNothingOfTheRunningOpenCode(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := fakeOpenCode(t)
	if out, code := bushi("install", "--runtime", "opencode"); code != 0 || strings.Contains(out, "loads Bushi by itself") || strings.Contains(out, "experimental") {
		t.Errorf("exit %d; an install that changed nothing says OpenCode loads it:\n%s", code, out)
	}
	if err := os.Remove(filepath.Join(dir, "plugins", "bushi", "instructions.md")); err != nil {
		t.Fatal(err)
	}
	if out, code := bushi("install", "--runtime", "opencode"); code != 0 || !strings.Contains(out, "loads Bushi by itself") || strings.Contains(out, "Restart") {
		t.Errorf("exit %d; an install that wrote a file does not say OpenCode loads it, or asks for a restart:\n%s", code, out)
	}
}

func TestOpenCodesRemediesInstallForOpenCode(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := fakeOpenCode(t)
	const command = "bushi install --runtime opencode"
	check := func(state string, args ...string) {
		t.Helper()
		out, _ := bushi(args...)
		// Any runtime's install drops the stale records.
		out = strings.ReplaceAll(out, "run bushi install or bushi uninstall in any config directory", "")
		if n := strings.Count(out, "bushi install"); n == 0 || n != strings.Count(out, command) {
			t.Errorf("%s: a remedy does not say %q:\n%s", state, command, out)
		}
	}
	doctor := []string{"doctor", "--runtime", "opencode", "--offline"}
	writer := filepath.Join(dir, "agents", "bushi-writer.md")
	writeFile(t, writer, "mine\n")
	check("changed by hand", doctor...)
	check("override not applied", "config", "set", "writer", "--runtime", "opencode", "--model", "acme/x")
	if err := os.Remove(writer); err != nil {
		t.Fatal(err)
	}
	check("missing", doctor...)
	if err := os.RemoveAll(filepath.Join(dir, "bushi")); err != nil {
		t.Fatal(err)
	}
	check("unrecorded", doctor...)
	check("config set without an install", "config", "set", "writer", "--runtime", "opencode", "--model", "acme/x")
	if out, _ := bushi("doctor", "--offline"); !strings.Contains(out, "fix: run bushi install\n") {
		t.Errorf("Claude Code's remedy changed:\n%s", out)
	}
}

func TestHelpNamesTheRuntimeFlagOfEveryCommandThatTakesIt(t *testing.T) {
	out, _ := bushi("help")
	for _, cmd := range []string{"install", "uninstall", "doctor", "config set", "config reset"} {
		i := strings.Index(out, "\n  "+cmd+" ")
		if i < 0 {
			t.Errorf("help lacks %s", cmd)
			continue
		}
		syntax, _, _ := strings.Cut(out[i+1:], strings.Repeat(" ", 32))
		if !strings.Contains(syntax, "[--runtime <runtime>]") {
			t.Errorf("help of %s lacks the flag: %q", cmd, syntax)
		}
	}
}
