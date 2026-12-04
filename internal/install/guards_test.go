package install

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
)

const pushRule = "Bash(git push *)"

// oldAskRules are the permissions.ask rules Bushi installed before it stopped guarding with ask rules.
var oldAskRules = []string{
	"Bash(git push *)", "Bash(git -C * push *)",
	"Bash(git reset --hard *)", "Bash(git -C * reset --hard *)",
	"Bash(git clean *)", "Bash(git -C * clean *)",
	"Bash(git branch -D *)", "Bash(git -C * branch -D *)",
	"Bash(git checkout -- *)", "Bash(git restore *)",
	"Bash(gh pr create *)", "Bash(gh pr merge *)",
	"Bash(ssh *)", "Bash(scp *)", "Bash(sftp *)", "Bash(rsync *)",
}

func askRules(t *testing.T, settings string) []string {
	t.Helper()
	raw, ok, err := jsonedit.Get(read(t, settings), []string{"permissions", "ask"})
	if err != nil || !ok {
		return nil
	}
	var rules []string
	if err := json.Unmarshal(raw, &rules); err != nil {
		t.Fatal(err)
	}
	return rules
}

// recordOldAskRules puts settings and the manifest in the state an install from before the change left:
// the ask rules appended after the user's own, each recorded as Bushi's unless the user already had it.
func recordOldAskRules(t *testing.T, opts Options, userRules []string) {
	t.Helper()
	dir := opts.Adapter.ConfigDir()
	settings := filepath.Join(dir, "settings.json")
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	all := append([]string(nil), userRules...)
	for _, rule := range oldAskRules {
		if slices.Contains(userRules, rule) {
			continue
		}
		value, err := json.Marshal(rule)
		if err != nil {
			t.Fatal(err)
		}
		hash, err := manifest.HashJSON(value)
		if err != nil {
			t.Fatal(err)
		}
		e := manifest.Entry{ID: "settings.permissions.ask." + rule, Kind: manifest.KindJSONElement, File: settings,
			JSONPath: []string{"permissions", "ask"}, Match: rule, Hash: hash}
		if len(userRules) == 0 {
			e.NewContainers = 1
		}
		m.Artifacts = append(m.Artifacts, e)
		all = append(all, rule)
	}
	value, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	editSettings(t, settings, jsonedit.SetOp([]string{"permissions", "ask"}, value))
	if err := manifest.Save(dir, m); err != nil {
		t.Fatal(err)
	}
}

func TestFreshInstallWritesNoAskRules(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := askRules(t, filepath.Join(opts.Adapter.ConfigDir(), "settings.json")); got != nil {
		t.Errorf("fresh install ask rules = %v, want none", got)
	}
}

func TestInstallRemovesTheAskRulesAnOlderInstallAdded(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	fresh := read(t, settings)
	recordOldAskRules(t, opts, nil)
	if got := askRules(t, settings); len(got) != len(oldAskRules) {
		t.Fatalf("old install ask rules = %d, want %d", len(got), len(oldAskRules))
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, settings); !bytes.Equal(got, fresh) {
		t.Errorf("settings after converge differ from a fresh install:\n%s", got)
	}
	m, err := manifest.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Artifacts {
		if e.Kind == manifest.KindJSONElement && e.JSONPath[len(e.JSONPath)-1] == "ask" {
			t.Errorf("manifest still records %s", e.ID)
		}
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, settings); !bytes.Equal(got, []byte(fixtureSettings)) {
		t.Errorf("settings after uninstall:\n%s", got)
	}
}

func TestInstallAndUninstallKeepTheUsersOwnAskRule(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	editSettings(t, settings, jsonedit.SetOp([]string{"permissions", "ask"}, []byte(`["`+pushRule+`"]`)))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	recordOldAskRules(t, opts, []string{pushRule})
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if rules := askRules(t, settings); len(rules) != 1 || rules[0] != pushRule {
		t.Errorf("after converge ask = %v, want only the user's rule", rules)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if rules := askRules(t, settings); len(rules) != 1 || rules[0] != pushRule {
		t.Errorf("after uninstall ask = %v, want only the user's rule", rules)
	}
}
