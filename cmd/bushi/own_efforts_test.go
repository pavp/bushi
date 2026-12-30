package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/install"
)

const providerEffort = `{"schema":7,"agents":{"general-purpose":{"model":"prov/x","effort":"turbo"},"bushi-writer":{"model":"prov/x","effort":"turbo"}}}`

func TestClaudeCodeStillRefusesAnEffortOfAnotherRuntimeInItsConfig(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	bushi := func(args ...string) (string, int) {
		var out bytes.Buffer
		code := run(args, &out, &out)
		return out.String(), code
	}
	if out, code := bushi("install"); code != 0 {
		t.Fatalf("install exit %d: %s", code, out)
	}
	path := filepath.Join(dir, "bushi", "config.json")
	writeFile(t, path, providerEffort)
	for _, args := range [][]string{{"install"}, {"config", "set", "verifier", "--model", "opus", "--effort", "high"}, {"config", "reset", "writer"}} {
		if out, code := bushi(args...); code == 0 || !strings.Contains(out, "unknown effort \"turbo\"") || !strings.Contains(out, path) {
			t.Errorf("%v: exit %d, %s; want a refusal that names %s", args, code, out, path)
		}
	}
	if out, _ := bushi("doctor", "--offline"); !strings.Contains(out, "fix or remove "+path) {
		t.Errorf("doctor does not point at the config:\n%s", out)
	}
	if got, _ := os.ReadFile(path); string(got) != providerEffort {
		t.Errorf("the refused commands changed the config to %s", got)
	}
}

func TestUninstallNamesTheRuntimeToRestart(t *testing.T) {
	bothInstalled(t)
	s, err := operations.Status()
	if err != nil {
		t.Fatal(err)
	}
	defer restoreShellConfigDir()
	seen := 0
	for _, c := range s.Candidates {
		if !c.Installed {
			continue
		}
		seen++
		if err := operations.Select(c); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := operations.Uninstall(install.Options{Out: &out}); err != nil {
			t.Fatal(err)
		}
		want, other := "Restart running Claude Code sessions so they drop Bushi's settings and output style.", "OpenCode"
		if c.Runtime == "opencode" {
			want, other = "Restart OpenCode: a running one keeps Bushi's plugin and agents until then.", "Claude Code"
		}
		if !strings.Contains(out.String(), want) || strings.Contains(out.String(), other) {
			t.Errorf("uninstalling %s says\n%s\nwant %q", c.Runtime, out.String(), want)
		}
	}
	if seen != 2 {
		t.Errorf("uninstalled %d installs, want one of each runtime", seen)
	}
}

func TestTheSuiteLeavesTheShellsInstallAlone(t *testing.T) {
	installHome(t)
	dir := fakeOpenCode(t)
	config := t.TempDir()
	if err := os.Symlink(dir, filepath.Join(config, "opencode")); err != nil {
		t.Fatal(err)
	}
	files := func() (n int) {
		filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				n++
			}
			return nil
		})
		return n
	}
	before := files()
	if before == 0 {
		t.Fatal("Bushi is not installed")
	}
	os.Unsetenv("OPENCODE_CONFIG_DIR")
	for _, env := range []string{"OPENCODE_CONFIG_DIR=" + dir, "XDG_CONFIG_HOME=" + config} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestUninstallNamesTheRuntimeToRestart$")
		cmd.Env = append(os.Environ(), env)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("with %s the test fails: %v\n%s", env, err, out)
		}
		if after := files(); after != before {
			t.Fatalf("with %s the test left %d of %d files", env, after, before)
		}
	}
}
