package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/tui"
)

func recordView(t *testing.T) string {
	m, _ := tui.New(cliOps{}).Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	return ansi.Strip(m.View().Content)
}

func recordSetup(t *testing.T) (home, rec string) {
	home, _ = filepath.EvalSymlinks(t.TempDir())
	rec, _ = filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	os.Unsetenv("CLAUDE_CONFIG_DIR")
	t.Setenv(globalrecord.HomeEnv, rec)
	return
}

func TestHomeFromStatusSuggestsInstallWhenTheOnlyRecordedInstallHasNoManifestAndLeavesTheRecordAlone(t *testing.T) {
	home, rec := recordSetup(t)
	r := globalrecord.New()
	r.Add(filepath.Join(home, ".claude-bushi"), "claude-code")
	if err := globalrecord.Save(rec, r); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(globalrecord.Path(rec))
	st1, _ := os.Stat(globalrecord.Path(rec))
	ents0, _ := os.ReadDir(rec)
	v := recordView(t)
	for _, w := range []string{"~/.claude", "● not installed", "▸ Install Bushi in ~/.claude"} {
		if !strings.Contains(v, w) {
			t.Errorf("missing %q\n%s", w, v)
		}
	}
	for _, w := range []string{"Installed in", "CLAUDE_CONFIG_DIR=", "~/.claude-bushi"} {
		if strings.Contains(v, w) {
			t.Errorf("unexpected %q\n%s", w, v)
		}
	}
	after, _ := os.ReadFile(globalrecord.Path(rec))
	st2, _ := os.Stat(globalrecord.Path(rec))
	ents1, _ := os.ReadDir(rec)
	if string(before) != string(after) || !st1.ModTime().Equal(st2.ModTime()) || len(ents0) != len(ents1) {
		t.Errorf("record dir changed: %d->%d entries", len(ents0), len(ents1))
	}
}

func TestHomeFromStatusSuggestsInstallWithoutARecord(t *testing.T) {
	_, rec := recordSetup(t)
	v := recordView(t)
	if !strings.Contains(v, "▸ Install Bushi in ~/.claude") || strings.Contains(v, "Installed in") {
		t.Errorf("no-record view wrong")
	}
	if ents, _ := os.ReadDir(rec); len(ents) != 0 {
		t.Errorf("Status created %d entries in record dir", len(ents))
	}
}

func TestHomeFromStatusSuggestsInstallWithAnEmptyRecord(t *testing.T) {
	_, rec := recordSetup(t)
	if err := globalrecord.Save(rec, globalrecord.New()); err != nil {
		t.Fatal(err)
	}
	v := recordView(t)
	if !strings.Contains(v, "▸ Install Bushi in ~/.claude") || strings.Contains(v, "Installed in") {
		t.Errorf("empty record view wrong\n%s", v)
	}
}

func TestHomeFromStatusSuggestsInstallWhenOnlyTheTargetIsRecorded(t *testing.T) {
	home, rec := recordSetup(t)
	r := globalrecord.New()
	r.Add(filepath.Join(home, ".claude")+"/", "claude-code")
	if err := globalrecord.Save(rec, r); err != nil {
		t.Fatal(err)
	}
	v := recordView(t)
	if !strings.Contains(v, "▸ Install Bushi in ~/.claude") || strings.Contains(v, "Installed in") {
		t.Errorf("self-only record view wrong\n%s", v)
	}
}

func TestHomeFromStatusSuggestsInstallWithAMalformedRecord(t *testing.T) {
	_, rec := recordSetup(t)
	os.WriteFile(globalrecord.Path(rec), []byte("{not json"), 0o644)
	v := recordView(t)
	if !strings.Contains(v, "▸ Install Bushi in ~/.claude") {
		t.Errorf("malformed view wrong\n%s", v)
	}
	b, _ := os.ReadFile(globalrecord.Path(rec))
	if string(b) != "{not json" {
		t.Errorf("malformed record rewritten")
	}
}
