package install

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
)

const pushRule = "Bash(git push *)"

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

func TestAskRuleTheUserAlreadyHadIsNeverClaimed(t *testing.T) {
	opts := setup(t)
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	editSettings(t, settings, jsonedit.SetOp([]string{"permissions", "ask"}, []byte(`["`+pushRule+`"]`)))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Artifacts {
		if e.Match == pushRule {
			t.Errorf("the user's rule was claimed: %+v", e)
		}
	}
	if n := bytes.Count(read(t, settings), []byte(pushRule)); n != 1 {
		t.Errorf("%s appears %d times", pushRule, n)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if rules := askRules(t, settings); len(rules) != 1 || rules[0] != pushRule {
		t.Errorf("after uninstall ask = %v, want only the user's rule", rules)
	}
}

func TestUninstallRemovesTheAskRulesAndTheArrayItCreated(t *testing.T) {
	opts := setup(t)
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := askRules(t, settings); len(got) != 16 {
		t.Fatalf("installed ask rules = %d, want 16", len(got))
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, settings); !bytes.Equal(got, []byte(fixtureSettings)) {
		t.Errorf("settings after uninstall:\n%s", got)
	}
}

func TestAskRuleTheUserRemovedIsAddedBack(t *testing.T) {
	opts := setup(t)
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	editSettings(t, settings, jsonedit.DeleteAtOp([]string{"permissions", "ask"}, 0))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := askRules(t, settings); len(got) != 16 {
		t.Errorf("ask rules after reinstall = %d, want 16", len(got))
	}
}
