package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
)

const hiddenAttribution = `{"commit":"","pr":"","sessionUrl":false}`

func attributionHash(t *testing.T, raw string) string {
	t.Helper()
	h, err := manifest.HashJSON([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestInstallHidesAttributionAndUninstallRemovesIt(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	if v, _, _ := jsonedit.Get(read(t, settings), []string{"attribution"}); attributionHash(t, string(v)) != attributionHash(t, hiddenAttribution) {
		t.Errorf("attribution = %s, want %s", v, hiddenAttribution)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, settings); string(got) != fixtureSettings {
		t.Errorf("settings.json not restored:\n%s", got)
	}
}

func TestInstallKeepsTheUsersOwnAttribution(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	own := strings.Replace(fixtureSettings, "\"theme\": \"auto\",", "\"theme\": \"auto\",\n  \"attribution\": {\"commit\": \"Signed-off-by: me\"},", 1)
	if err := os.WriteFile(settings, []byte(own), 0o644); err != nil {
		t.Fatal(err)
	}
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if v, _, _ := jsonedit.Get(read(t, settings), []string{"attribution", "commit"}); string(v) != `"Signed-off-by: me"` {
		t.Errorf("user's attribution changed: %s", v)
	}
	if !strings.Contains(out.String(), "settings.attribution") {
		t.Errorf("report does not mention the kept attribution:\n%s", out)
	}
}

// An install made when Bushi rendered attribution as false records that hash; whether the file still
// holds false or Claude Code's object form, doctor stays quiet and the next install moves to the object.
func TestInstallMigratesAnAttributionRecordedAsFalse(t *testing.T) {
	t.Parallel()
	for _, onDisk := range []string{"false", hiddenAttribution} {
		t.Run(onDisk, func(t *testing.T) {
			opts := installed(t)
			dir := opts.Adapter.ConfigDir()
			settings := filepath.Join(dir, "settings.json")
			doc, err := jsonedit.Set(read(t, settings), []string{"attribution"}, []byte(onDisk))
			if err != nil {
				t.Fatal(err)
			}
			os.WriteFile(settings, doc, 0o644)
			m, err := manifest.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			for i := range m.Artifacts {
				if m.Artifacts[i].ID == "settings.attribution" {
					m.Artifacts[i].Hash = attributionHash(t, "false")
				}
			}
			if err := manifest.Save(dir, m); err != nil {
				t.Fatal(err)
			}
			for _, f := range findingsByID(Check(opts.Adapter, opts.BushiPath), "artifacts") {
				if strings.Contains(f.Text(), "settings.attribution") && strings.Contains(f.Text(), "changed by hand") {
					t.Errorf("doctor finding: %s", f.Text())
				}
			}
			out := &bytes.Buffer{}
			opts.Out = out
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			if v, _, _ := jsonedit.Get(read(t, settings), []string{"attribution"}); attributionHash(t, string(v)) != attributionHash(t, hiddenAttribution) {
				t.Errorf("attribution = %s, want %s", v, hiddenAttribution)
			}
			for _, line := range strings.Split(out.String(), "\n") {
				if f := strings.Fields(line); len(f) > 1 && f[1] == "settings.attribution" && f[0] != "update" && f[0] != "unchanged" {
					t.Errorf("install plan line: %s", line)
				}
			}
			m, _ = manifest.Load(dir)
			for _, e := range m.Artifacts {
				if e.ID == "settings.attribution" && e.Hash != attributionHash(t, hiddenAttribution) {
					t.Errorf("recorded hash %s, want the object's", e.Hash)
				}
			}
		})
	}
}
