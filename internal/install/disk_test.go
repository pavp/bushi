package install

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/manifest"
)

func TestFindElementMatchesNestedString(t *testing.T) {
	t.Parallel()
	doc := []byte(`{"hooks": {"SessionStart": [{"hooks": [{"command": "other"}]}, {"hooks": [{"command": "/b/bushi hook session-start"}]}]}}`)
	i, raw, ok, err := findElement(doc, []string{"hooks", "SessionStart"}, "/b/bushi hook session-start")
	if err != nil || !ok || i != 1 {
		t.Fatalf("findElement = %d, %v, %v", i, ok, err)
	}
	if string(raw) != `{"hooks": [{"command": "/b/bushi hook session-start"}]}` {
		t.Errorf("raw = %s", raw)
	}
	if _, _, ok, _ := findElement(doc, []string{"hooks", "SessionStart"}, "absent"); ok {
		t.Error("matched a string that is not there")
	}
}

func TestApplyJSONCreatesMissingFileAndReplacesElements(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "nested", "settings.json")
	hook := manifest.Entry{File: path, JSONPath: []string{"hooks", "Stop"}, Match: "cmd"}
	if err := applyJSON([]jsonChange{elementChange(hook, []byte(`{"command": "cmd", "v": 1}`))}); err != nil {
		t.Fatal(err)
	}
	if err := applyJSON([]jsonChange{elementChange(hook, []byte(`{"command": "cmd", "v": 2}`))}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	_, raw, ok, _ := findElement(data, hook.JSONPath, "cmd")
	if !ok {
		t.Fatalf("element missing:\n%s", data)
	}
	if obs, _ := observedJSON(raw, data); obs.Hash != mustHash(t, `{"command":"cmd","v":2}`) {
		t.Errorf("element not replaced:\n%s", data)
	}
	if err := applyJSON([]jsonChange{elementChange(hook, nil)}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if _, _, ok, _ := findElement(data, hook.JSONPath, "cmd"); ok {
		t.Errorf("element not removed:\n%s", data)
	}
}

func TestObserveReportsAbsentAndMalformed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	e := manifest.Entry{Kind: manifest.KindJSON, File: filepath.Join(dir, "settings.json"), JSONPath: []string{"outputStyle"}}
	if obs, err := observe(e); err != nil || obs.Present {
		t.Errorf("missing file: %+v, %v", obs, err)
	}
	os.WriteFile(e.File, []byte(`{"x":`), 0o644)
	if _, err := observe(e); err == nil {
		t.Error("malformed settings observed without error")
	}
}

func TestLockIsExclusive(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	release, created, _, err := lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Error("first lock did not report creating Bushi's directory")
	}
	if _, _, _, err := lock(dir); !errors.Is(err, ErrLocked) {
		t.Errorf("second lock err = %v, want ErrLocked", err)
	}
	release()
	again, _, _, err := lock(dir)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	again()
}

func mustHash(t *testing.T, s string) string {
	t.Helper()
	h, err := manifest.HashJSON([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return h
}
