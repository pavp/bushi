package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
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
	if code != 0 || strings.Contains(out, "Restart OpenCode") || !reflect.DeepEqual(filesUnder(t, dir), before) {
		t.Errorf("dry run exit %d changed the directory or asks for a restart:\n%s", code, out)
	}
	out, code = bushi("install", "--runtime", "opencode")
	for _, want := range []string{"Restart OpenCode: a running one does not load Bushi until then.", "Bushi on OpenCode is experimental: the plan, publish and risk checks do not run there yet.", "bushi doctor --runtime opencode"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("install exit %d lacks %q:\n%s", code, want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins", "bushi", "index.js")); err != nil {
		t.Error(err)
	}
	out, code = bushi("doctor", "--runtime", "opencode", "--offline")
	if code != 0 || !strings.Contains(out, "opencode-plugin") || !strings.Contains(out, "has not started") {
		t.Errorf("doctor exit %d:\n%s", code, out)
	}
	for _, other := range []string{"engram", "claude-version"} {
		if strings.Contains(out, other) {
			t.Errorf("doctor on OpenCode reports %s:\n%s", other, out)
		}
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
		{[]string{"install", "--runtime", "opencode", "--no-plan-gate"}, "--no-plan-gate does nothing on OpenCode"},
		{[]string{"install", "--runtime", "opencode", "--no-engram"}, "--no-engram does nothing on OpenCode"},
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
