package install

import (
	"bytes"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

type refusingAdapter struct{ claude.Adapter }

func (refusingAdapter) Preflight() error { return errors.New("the runtime is not installed") }

func fileTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		files[path] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestAPreflightRefusalStopsTheInstallWithNothingWritten(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		opts := setup(t)
		dir := opts.Adapter.ConfigDir()
		opts.Adapter = refusingAdapter{opts.Adapter.(claude.Adapter)}
		opts.RecordDir = filepath.Join(t.TempDir(), "record")
		opts.DryRun = dryRun
		before := fileTree(t, dir)
		err := Install(opts)
		if err == nil || err.Error() != "the runtime is not installed" {
			t.Errorf("dry run %v: err %v, want the preflight's refusal", dryRun, err)
		}
		if after := fileTree(t, dir); !maps.Equal(after, before) {
			t.Errorf("dry run %v: the refused install changed %s:\nbefore %v\nafter %v", dryRun, dir, slices.Sorted(maps.Keys(before)), slices.Sorted(maps.Keys(after)))
		}
		if _, err := os.Stat(opts.RecordDir); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("dry run %v: the refused install created the record directory (%v)", dryRun, err)
		}
		if out := opts.Out.(*bytes.Buffer).String(); out != "" {
			t.Errorf("dry run %v: the refused install printed a plan:\n%s", dryRun, out)
		}
	}
}

type modelessAdapter struct{ claude.Adapter }

func (modelessAdapter) PermissionMode(string) (plan.Desired, error) { return plan.Desired{}, nil }

func TestARuntimeWithoutAPermissionModeInstallsChecksAndUninstallsWithoutOne(t *testing.T) {
	opts := setup(t)
	dir := opts.Adapter.ConfigDir()
	opts.Adapter = modelessAdapter{opts.Adapter.(claude.Adapter)}
	if err := Install(opts); err != nil {
		t.Fatalf("install: %v", err)
	}
	settings := filepath.Join(dir, "settings.json")
	if _, ok, err := jsonedit.Get(read(t, settings), []string{"permissions", "defaultMode"}); err != nil || ok {
		t.Errorf("settings.json has a default mode (%v): %s", err, read(t, settings))
	}
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(m.Artifacts, func(e manifest.Entry) bool { return e.ID == "" || strings.Contains(e.ID, "defaultMode") }) {
		t.Errorf("the manifest records a permission mode entry: %+v", m.Artifacts)
	}
	for _, f := range Check(opts.Adapter, opts.BushiPath) {
		if f.Level != check.OK {
			t.Errorf("doctor finding %s: %s", f.ID, f.Text())
		}
	}
	opts.Out = &bytes.Buffer{}
	if err := Uninstall(opts); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if got := read(t, settings); string(got) != fixtureSettings {
		t.Errorf("uninstall left settings.json:\n%s", got)
	}
}

// otherVocabulary names every tool, so the render shows which features reached it.
var otherVocabulary = content.Vocabulary{Product: "Other", Agent: "delegate", Skill: "load_skill", Shell: "run", Ask: "ask", FileEdit: "edit, write", GeneralAgent: "helper"}

type sectionlessAdapter struct{ claude.Adapter }

func (sectionlessAdapter) Features() content.Features {
	return content.Features{NoMemorySection: true, Vocabulary: otherVocabulary}
}

func TestTheAdapterSuppliesTheFeaturesAndTheUsersOptOutsStillApply(t *testing.T) {
	opts := setup(t)
	a := sectionlessAdapter{opts.Adapter.(claude.Adapter)}
	cfg := &config.Config{}
	if err := cfg.SetOptOut(config.OptOutContext7, true); err != nil {
		t.Fatal(err)
	}
	desired, err := desiredFor(a, opts.BushiPath, cfg)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]string{}
	for _, d := range desired {
		byID[d.ID] = string(d.Content)
	}
	style := byID["output-style"]
	if strings.Contains(style, "### Memory") || !strings.Contains(style, "Delegate through the delegate tool") {
		t.Errorf("the output style does not follow the adapter's features:\n%s", style)
	}
	if !strings.Contains(byID["agent.bushi-writer"], "Make no memory writes") {
		t.Error("the writer lost its memory boundary although Engram stays")
	}
	if _, ok := byID["claude.mcpServers.context7"]; ok {
		t.Error("the Context7 opt-out was dropped")
	}
}
