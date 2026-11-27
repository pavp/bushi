package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

// withExtra appends literal artifacts to what the real adapter renders.
type withExtra struct {
	Adapter
	extra func(dir string) []plan.Desired
}

func (w withExtra) Render(s content.DesiredState, bushiPath string) ([]plan.Desired, error) {
	out, err := w.Adapter.Render(s, bushiPath)
	return append(out, w.extra(w.ConfigDir())...), err
}

func jsonDesired(t *testing.T, id string, kind manifest.Kind, file string, path []string, match, value string) plan.Desired {
	t.Helper()
	hash, err := manifest.HashJSON([]byte(value))
	if err != nil {
		t.Fatal(err)
	}
	return plan.Desired{Entry: manifest.Entry{ID: id, Kind: kind, File: file, JSONPath: path, Match: match, Hash: hash}, Content: []byte(value)}
}

func TestSeedIsAddedOnceAndNeverAgainAfterTheUserRemovesIt(t *testing.T) {
	opts := setup(t)
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	opts.Adapter = withExtra{opts.Adapter, func(dir string) []plan.Desired {
		d := jsonDesired(t, "deny.ssh", manifest.KindJSONElement, settings, []string{"permissions", "deny"}, "Read(~/.ssh/*)", `"Read(~/.ssh/*)"`)
		d.SeedIf = func(doc []byte) bool {
			_, ok, _ := jsonedit.Get(doc, []string{"permissions", "deny"})
			return !ok
		}
		return []plan.Desired{d}
	}}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(read(t, settings), []byte("Read(~/.ssh/*)")) {
		t.Fatal("seed not added")
	}
	data, err := jsonedit.Apply(read(t, settings), []jsonedit.Op{jsonedit.DeleteAtOp([]string{"permissions", "deny"}, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, data, 0o644); err != nil {
		t.Fatal(err)
	}

	out := &bytes.Buffer{}
	opts.Out = out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(read(t, settings), []byte("Read(~/.ssh/*)")) {
		t.Error("seed re-added after the user removed it")
	}
	if !strings.Contains(out.String(), "seed-removed") {
		t.Errorf("report:\n%s", out)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, settings); string(got) != fixtureSettings {
		t.Errorf("empty deny Bushi created not pruned on uninstall:\n%s", got)
	}
}

func TestOverwriteIfRecordsOutcomeAndRestoresOnUninstall(t *testing.T) {
	opts := setup(t)
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	opts.Adapter = withExtra{opts.Adapter, func(dir string) []plan.Desired {
		d := jsonDesired(t, "settings.theme", manifest.KindJSON, settings, []string{"theme"}, "", `"dark"`)
		d.OnForeign = plan.OverwriteIf
		d.Overwritable = func(v []byte) bool { return string(v) == `"auto"` }
		return []plan.Desired{d}
	}}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := jsonedit.Get(read(t, settings), []string{"theme"}); string(v) != `"dark"` {
		t.Errorf("theme = %s, want overwritten", v)
	}
	m, _ := manifest.Load(opts.Adapter.ConfigDir())
	var e manifest.Entry
	for _, a := range m.Artifacts {
		if a.ID == "settings.theme" {
			e = a
		}
	}
	if e.Outcome != plan.OutcomeOverwritten || e.Previous == nil || string(e.Previous.Value) != `"auto"` {
		t.Errorf("recorded entry = %+v", e)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, settings); string(got) != fixtureSettings {
		t.Errorf("settings.json not restored:\n%s", got)
	}
}
