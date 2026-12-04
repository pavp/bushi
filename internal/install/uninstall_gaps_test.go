package install

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
)

func TestUninstallDeletesSettingsItCreated(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		userEdit string
		wantFile bool
	}{
		{"untouched settings file is deleted", "", false},
		{"settings file the user added to is kept", "theme", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := setup(t)
			settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
			os.Remove(settings)
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			if tt.userEdit != "" {
				os.WriteFile(settings, bytes.Replace(read(t, settings), []byte("{"), []byte("{\"theme\": \"dark\","), 1), 0o644)
			}
			if err := Uninstall(opts); err != nil {
				t.Fatal(err)
			}
			_, err := os.Stat(settings)
			if got := err == nil; got != tt.wantFile {
				t.Fatalf("settings.json present = %v, want %v", got, tt.wantFile)
			}
			if tt.wantFile {
				if v, _, _ := jsonedit.Get(read(t, settings), []string{"theme"}); string(v) != `"dark"` {
					t.Errorf("kept settings.json lost the user's key: %s", read(t, settings))
				}
			}
		})
	}
}

func TestUninstallWithoutManifestReportsLeftoversAndDeletesNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		break_ func(dir string)
	}{
		{"manifest missing", func(dir string) { os.Remove(manifest.Path(dir)) }},
		{"manifest corrupt", func(dir string) { os.WriteFile(manifest.Path(dir), []byte("{not json"), 0o600) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := setup(t)
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			dir := opts.Adapter.ConfigDir()
			tt.break_(dir)
			settings := filepath.Join(dir, "settings.json")
			before := read(t, settings)
			out := &bytes.Buffer{}
			opts.Out = out
			opts.BushiPath = "/moved/bushi-renamed"
			err := Uninstall(opts)
			if !errors.Is(err, ErrUnrecorded) {
				t.Fatalf("err = %v, want ErrUnrecorded", err)
			}
			if !bytes.Equal(before, read(t, settings)) {
				t.Error("settings.json changed")
			}
			for _, f := range []string{"output-styles/bushi.md", "agents/bushi-explorer.md"} {
				if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
					t.Errorf("%s deleted", f)
				}
				if !strings.Contains(out.String(), filepath.Join(dir, f)) {
					t.Errorf("report does not list %s:\n%s", f, out)
				}
			}
			for _, want := range []string{"settings.outputStyle", "settings.hooks.SessionStart"} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("report does not list %s:\n%s", want, out)
				}
			}
		})
	}
}

func TestUninstallAsksBeforeChangingAnything(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		answer  bool
		wantErr error
		removed bool
	}{
		{"declined leaves everything", false, ErrCancelled, false},
		{"accepted uninstalls", true, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := setup(t)
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			out := &bytes.Buffer{}
			opts.Out = out
			planShown := false
			opts.Confirm = func() (bool, error) {
				planShown = strings.Contains(out.String(), "output-style")
				return tt.answer, nil
			}
			if err := Uninstall(opts); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if !planShown {
				t.Error("confirmation asked before the plan was shown")
			}
			_, err := os.Stat(filepath.Join(opts.Adapter.ConfigDir(), "output-styles", "bushi.md"))
			if removed := errors.Is(err, os.ErrNotExist); removed != tt.removed {
				t.Errorf("output style removed = %v, want %v", removed, tt.removed)
			}
		})
	}
}
