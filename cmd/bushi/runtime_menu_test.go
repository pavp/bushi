package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/tui"
)

// bothInstalled is a home with Bushi in one directory of each runtime, neither named by the shell.
func bothInstalled(t *testing.T) (claudeDir, openCodeDir, record string) {
	t.Helper()
	home, _, other := installHome(t)
	installInto(t, other)
	openCodeDir = fakeOpenCode(t)
	os.Unsetenv("OPENCODE_CONFIG_DIR")
	return other, openCodeDir, filepath.Join(home, ".bushi")
}

func TestTheMenuReachesAnInstallOfEachRuntime(t *testing.T) {
	claudeDir, dir, _ := bothInstalled(t)
	s, err := operations.Status()
	if err != nil {
		t.Fatal(err)
	}
	k := slices.IndexFunc(s.Candidates, func(c ops.Candidate) bool { return globalrecord.SameDir(c.Dir, dir) })
	if k < 0 || s.Candidates[k].Runtime != "opencode" || !s.Candidates[k].Installed || !s.Candidates[k].Current || s.Runtime != "claude-code" {
		t.Fatalf("status %+v lacks a current OpenCode install in %s", s, dir)
	}
	if err := operations.Select(s.Candidates[k]); err != nil {
		t.Fatal(err)
	}
	s, err = operations.Status()
	if err != nil || s.Runtime != "opencode" || s.RuntimeVersion != "2.6.7" || !globalrecord.SameDir(s.ConfigDir, dir) || !s.Installed || !s.Current || os.Getenv("OPENCODE_CONFIG_DIR") == "" {
		t.Errorf("after Select: %+v, %v; want OpenCode 2.6.7 current in %s", s, err, dir)
	}
	agents, err := operations.Agents()
	if err != nil || len(agents) != 5 || agents[4].Name != "general" || !strings.HasPrefix(agents[4].Role, "OpenCode's built-in") {
		t.Errorf("agents on OpenCode %+v, %v; want Bushi's four and OpenCode's general", agents, err)
	}
	if m, err := operations.Models(); err != nil || m.CatalogErr != nil || len(m.Agents) != 5 || len(m.Catalog) != 1 || m.Catalog[0].ID != "acme/x" {
		t.Errorf("models on OpenCode %+v, %v; want its own list", m, err)
	}
	path := os.Getenv("PATH")
	os.Setenv("PATH", t.TempDir())
	if m, err := operations.Models(); err != nil || m.CatalogErr == nil || len(m.Agents) != 5 {
		t.Errorf("models without OpenCode %+v, %v; want the agents and why the list is missing", m, err)
	}
	os.Setenv("PATH", path)
	var stderr bytes.Buffer
	afterTUI(tea.Model(tui.Model{}), &stderr)
	if v, set := os.LookupEnv("OPENCODE_CONFIG_DIR"); set {
		t.Errorf("after the menu OPENCODE_CONFIG_DIR=%q; want the shell's unset variable", v)
	}
	os.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	if s, err := operations.Status(); err != nil || s.Runtime != "claude-code" || s.ConfigDir != claudeDir {
		t.Errorf("after the menu the commands target %+v, %v; want Claude Code in %s", s, err, claudeDir)
	}
}

func TestInstallOffersTheOtherRuntime(t *testing.T) {
	claudeDir, dir, _ := bothInstalled(t)
	shellOpenCodeDir = dir
	defer func() { shellOpenCodeDir = "" }()
	got := operations.OtherRuntime()
	if got.Runtime != "opencode" || !globalrecord.SameDir(got.Dir, dir) || got.Version != "2.6.7" || got.Problem != "" || !got.Installed || !got.Current {
		t.Errorf("from Claude Code: %+v; want the OpenCode install in %s", got, dir)
	}
	defer restoreShellConfigDir()
	if err := operations.Select(got.Candidate); err != nil {
		t.Fatal(err)
	}
	if back := operations.OtherRuntime(); back.Runtime != "claude-code" || back.Problem != "" || back.Installed || back.Dir == claudeDir {
		t.Errorf("from OpenCode: %+v; want the shell's Claude Code directory", back)
	}
	if s, err := operations.Status(); err != nil || s.RuntimeProblem != "" {
		t.Errorf("status on a usable OpenCode: %+v, %v", s, err)
	}
	path := os.Getenv("PATH")
	os.Setenv("PATH", t.TempDir())
	if s, err := operations.Status(); err != nil || s.Runtime != "opencode" || s.RuntimeProblem == "" {
		t.Errorf("status on OpenCode without it: %+v, %v; want the reason", s, err)
	}
	os.Setenv("PATH", path)
	restoreShellConfigDir()
	t.Setenv("PATH", t.TempDir())
	if got := operations.OtherRuntime(); got.Problem == "" || got.Command != "npm install -g @opencode/cli@latest" {
		t.Errorf("without OpenCode: %+v; want the reason and the command", got)
	}
}

func TestSelectUnsetsTheVariableForOpenCodesDefaultDirectory(t *testing.T) {
	home, _, _ := installHome(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	t.Setenv("OPENCODE_CONFIG_DIR", "/elsewhere")
	defer restoreShellConfigDir()
	if err := operations.Select(ops.Candidate{Dir: filepath.Join(home, "xdg", "opencode"), Runtime: "opencode"}); err != nil {
		t.Fatal(err)
	}
	if v, set := os.LookupEnv("OPENCODE_CONFIG_DIR"); set {
		t.Errorf("OPENCODE_CONFIG_DIR=%q for the default directory", v)
	}
}

func TestAnUpgradeConvergesEachInstallWithItsOwnRuntime(t *testing.T) {
	claudeDir, dir, record := bothInstalled(t)
	instructions := filepath.Join(dir, "plugins", "bushi", "instructions.md")
	if err := os.Remove(instructions); err != nil {
		t.Fatal(err)
	}
	u, err := refreshInstalls(record, io.Discard)
	if err != nil || len(u.Failed) != 0 || len(u.Converged) != 2 || !slices.Equal(u.Runtimes, []string{"claude-code", "opencode"}) {
		t.Errorf("refresh %+v, %v; want both installs converged", u, err)
	}
	var out bytes.Buffer
	if code := convergeAndReport(record, "0.1.0", &out, &out); code != 0 || !strings.Contains(out.String(), "Restart your Claude Code sessions: running ones keep the old hooks and engram.\nA running OpenCode loads the new version by itself.\n") {
		t.Errorf("exit %d; the upgrade does not say what each runtime needs:\n%s", code, out.String())
	}
	upgradeEngram = func(string) engram.Upgraded { return engram.Upgraded{From: "1", To: "2"} }
	t.Cleanup(func() { upgradeEngram = defaultUpgradeEngram })
	out.Reset()
	if code := convergeAndReport(record, "", &out, &out); code != 0 || !strings.Contains(out.String(), "\nTo use the new engram in OpenCode, run opencode service restart; it ends the sessions running in it.\n") || strings.Contains(out.String(), "Restart your") || strings.Contains(out.String(), "loads the new version") {
		t.Errorf("exit %d; an upgrade of engram alone does not name only OpenCode's restart:\n%s", code, out.String())
	}
	if _, err := os.Stat(instructions); err != nil {
		t.Errorf("the OpenCode install was not converged: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); err == nil {
		t.Error("the upgrade wrote Claude Code's settings into OpenCode's directory")
	}
	if _, err := os.Stat(filepath.Join(claudeDir, "plugins", "bushi")); err == nil {
		t.Error("the upgrade wrote OpenCode's plugin into Claude Code's directory")
	}
}

func TestAnOpenCodeInstallOfAnotherBushiIsLeftAlone(t *testing.T) {
	_, dir, record := bothInstalled(t)
	other := filepath.Join(t.TempDir(), "bushi")
	writeFile(t, other, "#!/bin/sh\n")
	settings := filepath.Join(dir, "plugins", "bushi", "settings.json")
	writeFile(t, settings, `{"bin":"`+other+`"}`)
	s, err := operations.Status()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(s.Candidates, func(c ops.Candidate) bool { return c.Runtime == "opencode" && c.Foreign == other }) {
		t.Errorf("candidates %+v; want the OpenCode install run by %s", s.Candidates, other)
	}
	var out bytes.Buffer
	if u, err := refreshInstalls(record, &out); err != nil || len(u.Converged) != 1 || len(u.Skipped) != 1 || u.Skipped[0].Binary != other {
		t.Errorf("refresh %+v, %v; want the other bushi's install skipped", u, err)
	}
	if !strings.Contains(out.String(), ": plugin runs "+other+"\n") {
		t.Errorf("the upgrade does not say what runs the other bushi:\n%s", out.String())
	}
}
