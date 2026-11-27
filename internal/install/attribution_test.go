package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/jsonedit"
)

func TestInstallHidesAttributionAndUninstallRemovesIt(t *testing.T) {
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	if v, _, _ := jsonedit.Get(read(t, settings), []string{"attribution"}); string(v) != "false" {
		t.Errorf("attribution = %s, want false", v)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, settings); string(got) != fixtureSettings {
		t.Errorf("settings.json not restored:\n%s", got)
	}
}

func TestInstallKeepsTheUsersOwnAttribution(t *testing.T) {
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
