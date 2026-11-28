package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bushi"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(dir), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func intp(n int) *int { return &n }

func TestMissingConfigResolvesToDefaults(t *testing.T) {
	c, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Resolve(nil); got != content.DefaultThresholds {
		t.Errorf("Resolve = %+v, want defaults", got)
	}
	if c.OptedOut(OptOutContext7) {
		t.Error("context7 opted out without a config")
	}
}

func TestPrecedenceFrontmatterThenConfigThenDefault(t *testing.T) {
	dir := writeConfig(t, `{"schema": 1, "thresholds": {"sliceBudget": 600, "sequentialLookups": 7, "taskLogEntries": 50}}`)
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := c.Resolve(&Thresholds{SliceBudget: intp(800)})
	want := content.DefaultThresholds
	want.SliceBudget = 800
	want.SequentialLookups = 7
	want.TaskLogEntries = 50
	if got != want {
		t.Errorf("Resolve = %+v, want %+v", got, want)
	}
}

func TestLoadRejectsWhatItCannotUnderstand(t *testing.T) {
	cases := map[string]struct {
		body string
		want error
		msg  string
	}{
		"malformed":     {`{"schema": 1,`, ErrInvalid, ""},
		"unknown key":   {`{"schema": 1, "thresholds": {"sliceBudegt": 600}}`, ErrInvalid, "sliceBudegt"},
		"out of range":  {`{"schema": 1, "thresholds": {"sliceBudget": 0}}`, ErrInvalid, "sliceBudget must be at least 1"},
		"wrong type":    {`{"schema": 1, "thresholds": {"sliceBudget": "400"}}`, ErrInvalid, ""},
		"unknown opt":   {`{"schema": 1, "optOuts": ["engram-typo"]}`, ErrInvalid, "engram-typo"},
		"no schema":     {`{"optOuts": ["context7"]}`, ErrInvalid, "schema"},
		"trailing data": {`{"schema": 1} {}`, ErrInvalid, "after top-level value"},
		"newer schema":  {`{"schema": 3, "future": true}`, ErrNewerSchema, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tc.body))
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if !strings.Contains(err.Error(), tc.msg) {
				t.Errorf("err = %q, want it to mention %q", err, tc.msg)
			}
		})
	}
}

func TestSaveSkipsAnAllDefaultConfig(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, &Config{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Path(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("default config written: %v", err)
	}
}

func TestOptOutPersistsAndClears(t *testing.T) {
	dir := t.TempDir()
	c, _ := Load(dir)
	if err := c.SetOptOut(OptOutContext7, true); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, c); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("config mode = %o, want 600", info.Mode().Perm())
	}
	got, err := Load(dir)
	if err != nil || !got.OptedOut(OptOutContext7) {
		t.Fatalf("reloaded opt-out = %v, err %v", got, err)
	}

	if err := got.SetOptOut(OptOutContext7, false); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, got); err != nil {
		t.Fatal(err)
	}
	again, err := Load(dir)
	if err != nil || again.OptedOut(OptOutContext7) {
		t.Errorf("cleared opt-out still set: %v, err %v", again, err)
	}
}

func TestSetOptOutRejectsUnknownNames(t *testing.T) {
	if err := (&Config{}).SetOptOut("telemetry", true); err == nil {
		t.Error("unknown opt-out accepted")
	}
}
