package install

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
)

func TestInstallRetiresTheNotificationHook(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	dir := opts.Adapter.ConfigDir()
	settingsPath := filepath.Join(dir, "settings.json")
	if bytes.Contains(read(t, settingsPath), []byte("hook notification")) {
		t.Fatal("install wrote the Notification hook")
	}

	const command = "/opt/bin/bushi hook notification"
	value := []byte(`{"hooks":[{"command":"/opt/bin/bushi hook notification","timeout":5,"type":"command"}],"matcher":"permission_prompt|elicitation_dialog"}`)
	settings, err := jsonedit.Append(read(t, settingsPath), []string{"hooks", "Notification"}, value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, settings, 0o644); err != nil {
		t.Fatal(err)
	}
	hash, err := manifest.HashJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.Artifacts = append(m.Artifacts, manifest.Entry{ID: "settings.hooks.Notification", Kind: manifest.KindJSONElement, File: settingsPath, JSONPath: []string{"hooks", "Notification"}, Match: command, NewContainers: 1, Hash: hash})
	if err := manifest.Save(dir, m); err != nil {
		t.Fatal(err)
	}

	leftover := "settings.hooks.Notification (" + settingsPath + "): no longer part of Bushi"
	findings := Check(opts.Adapter, opts.BushiPath)
	if !slices.ContainsFunc(findings, func(f check.Finding) bool { return f.ID == "artifacts" && f.Message == leftover }) {
		t.Errorf("check does not report %q: %+v", leftover, findings)
	}

	var out bytes.Buffer
	opts.Out = &out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), planLine("retire", "settings.hooks.Notification", settingsPath)) {
		t.Errorf("install report lacks the retirement:\n%s", out.String())
	}
	if got := read(t, settingsPath); bytes.Contains(got, []byte("Notification")) {
		t.Errorf("Notification hook left in settings:\n%s", got)
	}
	m, err = manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Artifacts {
		if e.ID == "settings.hooks.Notification" {
			t.Errorf("manifest still records %+v", e)
		}
	}
}

func TestInstallKeepsTheUsersOwnNotificationHook(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	dir := opts.Adapter.ConfigDir()
	settingsPath := filepath.Join(dir, "settings.json")

	const command = "/opt/bin/bushi hook notification"
	bushi := []byte(`{"hooks":[{"command":"/opt/bin/bushi hook notification","timeout":5,"type":"command"}],"matcher":"permission_prompt|elicitation_dialog"}`)
	own := []byte(`{"hooks":[{"command":"say hi","type":"command"}],"matcher":"idle_prompt"}`)
	settings := read(t, settingsPath)
	for _, value := range [][]byte{own, bushi} {
		var err error
		if settings, err = jsonedit.Append(settings, []string{"hooks", "Notification"}, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(settingsPath, settings, 0o644); err != nil {
		t.Fatal(err)
	}
	hash, err := manifest.HashJSON(bushi)
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.Artifacts = append(m.Artifacts, manifest.Entry{ID: "settings.hooks.Notification", Kind: manifest.KindJSONElement, File: settingsPath, JSONPath: []string{"hooks", "Notification"}, Match: command, Hash: hash})
	if err := manifest.Save(dir, m); err != nil {
		t.Fatal(err)
	}

	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	got := read(t, settingsPath)
	if bytes.Contains(got, []byte("hook notification")) {
		t.Errorf("Bushi's Notification hook left in settings:\n%s", got)
	}
	if !bytes.Contains(got, []byte(`"say hi"`)) || !bytes.Contains(got, []byte("Notification")) {
		t.Errorf("the user's own Notification hook was removed:\n%s", got)
	}
}
