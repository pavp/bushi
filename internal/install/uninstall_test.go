package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

func TestUninstallRestoresSettingsByteForByte(t *testing.T) {
	t.Parallel()
	fixtures := map[string]string{
		"style overwritten, hooks created":  fixtureSettings,
		"no style, empty hooks object kept": "{\n  \"hooks\": {},\n  \"theme\": \"auto\"\n}\n",
		"existing hook arrays kept":         "{\"hooks\":{\"SessionStart\":[{\"hooks\":[{\"type\":\"command\",\"command\":\"mine\"}]}]}}",
	}
	for name, fixture := range fixtures {
		t.Run(name, func(t *testing.T) {
			opts := setup(t)
			settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
			os.WriteFile(settings, []byte(fixture), 0o644)
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			if err := Uninstall(opts); err != nil {
				t.Fatalf("Uninstall: %v", err)
			}
			if got := read(t, settings); string(got) != fixture {
				t.Errorf("settings.json not restored:\ngot\n%s\nwant\n%s", got, fixture)
			}
			for _, f := range []string{"output-styles/bushi.md", "agents/bushi-explorer.md", "bushi"} {
				if _, err := os.Stat(filepath.Join(opts.Adapter.ConfigDir(), f)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%s still present", f)
				}
			}
		})
	}
}

func TestUninstallRemovesOnlyDirectoriesItCreated(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	dir := opts.Adapter.ConfigDir()
	os.MkdirAll(filepath.Join(dir, "agents"), 0o755)
	os.WriteFile(filepath.Join(dir, "agents", "mine.md"), []byte("x"), 0o644)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "output-styles")); !errors.Is(err, os.ErrNotExist) {
		t.Error("output-styles/, created by install, still present")
	}
	if _, err := os.Stat(filepath.Join(dir, "agents", "mine.md")); err != nil {
		t.Error("pre-existing agents/ or its file removed")
	}
}

func TestUninstallKeepsWhatTheUserChanged(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	dir := opts.Adapter.ConfigDir()
	agent := filepath.Join(dir, "agents", "bushi-explorer.md")
	os.WriteFile(agent, []byte("mine now"), 0o644)
	settings := filepath.Join(dir, "settings.json")
	os.WriteFile(settings, bytes.Replace(read(t, settings), []byte(`"outputStyle": "Bushi"`), []byte(`"outputStyle": "Mine"`), 1), 0o644)
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if string(read(t, agent)) != "mine now" {
		t.Error("modified agent removed")
	}
	if !bytes.Contains(read(t, settings), []byte(`"outputStyle": "Mine"`)) {
		t.Error("outputStyle the user changed was restored over")
	}
	if bytes.Contains(read(t, settings), []byte("bushi hook")) {
		t.Error("hook entry left behind")
	}
	if strings.Count(out.String(), "keep") != 2 {
		t.Errorf("report should list two kept artifacts:\n%s", out)
	}
}

func TestUninstallDryRunWritesNothing(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	before := read(t, settings)
	out := &bytes.Buffer{}
	opts.Out, opts.DryRun = out, true
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, read(t, settings)) {
		t.Error("dry run changed settings.json")
	}
	if !strings.Contains(out.String(), "restore") || !strings.Contains(out.String(), "remove") {
		t.Errorf("plan:\n%s", out)
	}
}

func TestUninstallWithoutInstallIsANoOp(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(opts.Adapter.ConfigDir(), "settings.json")); string(got) != fixtureSettings {
		t.Error("settings.json changed")
	}
	if !strings.Contains(out.String(), "no Bushi install") {
		t.Errorf("output: %s", out)
	}
}

func TestUninstallByAnOlderBushiRefusesAndChangesNothing(t *testing.T) {
	t.Parallel()
	for _, newer := range []string{"manifest", "record"} {
		t.Run(newer, func(t *testing.T) {
			opts := withRecord(t, setup(t))
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			path, want := manifest.Path(opts.Adapter.ConfigDir()), manifest.ErrNewerSchema
			if newer == "record" {
				path, want = globalrecord.Path(opts.RecordDir), globalrecord.ErrNewerSchema
			}
			// A newer bushi installed last: its schema is above what this binary reads.
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err := json.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			doc["schema"] = 99
			data, _ = json.Marshal(doc)
			if err := os.WriteFile(path, data, 0o600); err != nil {
				t.Fatal(err)
			}
			before := snapshot(t, opts.Adapter.ConfigDir()) + snapshot(t, opts.RecordDir)
			if err := Uninstall(opts); !errors.Is(err, want) {
				t.Fatalf("Uninstall = %v, want %v", err, want)
			}
			if after := snapshot(t, opts.Adapter.ConfigDir()) + snapshot(t, opts.RecordDir); after != before {
				t.Errorf("an older bushi changed files before refusing:\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}
