package install

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/jsonedit"
)

func denyRules(t *testing.T, settings string) ([]string, bool) {
	t.Helper()
	raw, ok, err := jsonedit.Get(read(t, settings), []string{"permissions", "deny"})
	if err != nil || !ok {
		return nil, false
	}
	var rules []string
	if err := json.Unmarshal(raw, &rules); err != nil {
		t.Fatal(err)
	}
	return rules, true
}

func TestInstallSeedsTheDenyRulesWhenTheUserHasNone(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if rules, _ := denyRules(t, settings); len(rules) != 24 {
		t.Fatalf("seeded %d deny rules, want 24", len(rules))
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, settings); !bytes.Equal(got, []byte(fixtureSettings)) {
		t.Errorf("settings after uninstall:\n%s", got)
	}
}

func TestInstallNeverSeedsIntoTheUsersDenyList(t *testing.T) {
	t.Parallel()
	for _, deny := range []string{`[]`, `["Read(./private/**)"]`} {
		opts := setup(t)
		settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
		editSettings(t, settings, jsonedit.SetOp([]string{"permissions", "deny"}, []byte(deny)))
		before := read(t, settings)
		if err := Install(opts); err != nil {
			t.Fatal(err)
		}
		raw, _, _ := jsonedit.Get(read(t, settings), []string{"permissions", "deny"})
		if compactJSON(t, string(raw)) != deny {
			t.Errorf("deny %s became %s", deny, raw)
		}
		if err := Uninstall(opts); err != nil {
			t.Fatal(err)
		}
		if after := read(t, settings); !bytes.Equal(before, after) {
			t.Errorf("deny %s: settings after uninstall:\n%s", deny, after)
		}
	}
}

func TestDenySeedTheUserRemovedIsNotAddedBack(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	editSettings(t, settings, jsonedit.DeleteAtOp([]string{"permissions", "deny"}, 4))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	rules, _ := denyRules(t, settings)
	if len(rules) != 23 {
		t.Errorf("deny rules after reinstall = %d, want 23", len(rules))
	}
}
