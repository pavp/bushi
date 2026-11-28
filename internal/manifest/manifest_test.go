package manifest

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingManifestIsEmpty(t *testing.T) {
	m, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if m.Schema != SchemaVersion || len(m.Artifacts) != 0 || m.Pending != nil {
		t.Errorf("empty manifest = %+v", m)
	}
}

func TestSaveThenLoadRoundTrips(t *testing.T) {
	dir := t.TempDir()
	m := New("claude-code")
	m.Artifacts = []Entry{
		{ID: "output-style", Kind: KindFile, File: "/c/output-styles/bushi.md", Hash: "h1"},
		{ID: "settings.outputStyle", Kind: KindJSON, File: "/c/settings.json", JSONPath: []string{"outputStyle"}, Hash: "h2",
			Previous: &Previous{Present: true, Value: []byte(`"Neutral"`)}},
	}
	if err := Save(dir, m); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "bushi", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("manifest mode = %o, want 600", info.Mode().Perm())
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Runtime != "claude-code" || len(got.Artifacts) != 2 || string(got.Artifacts[1].Previous.Value) != `"Neutral"` {
		t.Errorf("round trip = %+v", got)
	}
}

func TestLoadReadsSchemaOneAndSavesCurrent(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "bushi"), 0o700)
	os.WriteFile(Path(dir), []byte(`{"schema": 1, "runtime": "claude-code", "artifacts": [{"id": "output-style", "kind": "file", "file": "/c/o.md", "hash": "h"}]}`), 0o600)
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Artifacts) != 1 || m.Artifacts[0].ID != "output-style" {
		t.Fatalf("schema 1 manifest = %+v", m)
	}
	if err := Save(dir, m); err != nil {
		t.Fatal(err)
	}
	again, err := Load(dir)
	if err != nil || again.Schema != SchemaVersion {
		t.Errorf("saved schema = %d, err %v; want %d", again.Schema, err, SchemaVersion)
	}
}

func TestLoadRefusesNewerSchema(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "bushi"), 0o700)
	os.WriteFile(filepath.Join(dir, "bushi", "manifest.json"), []byte(`{"schema": 99}`), 0o600)
	if _, err := Load(dir); !errors.Is(err, ErrNewerSchema) {
		t.Errorf("err = %v, want ErrNewerSchema", err)
	}
}

func TestLoadRejectsCorruptManifest(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "bushi"), 0o700)
	os.WriteFile(filepath.Join(dir, "bushi", "manifest.json"), []byte(`{"schema":`), 0o600)
	if _, err := Load(dir); !errors.Is(err, ErrCorrupt) {
		t.Errorf("err = %v, want ErrCorrupt", err)
	}
}

func TestIntentRecordMakesPendingEntriesOwned(t *testing.T) {
	dir := t.TempDir()
	m := New("claude-code")
	m.Artifacts = []Entry{{ID: "agent", Kind: KindFile, Hash: "old"}}
	planned := []Entry{{ID: "agent", Kind: KindFile, Hash: "new"}, {ID: "hook", Kind: KindJSON, Hash: "hook-h"}}
	if err := m.BeginIntent(dir, planned); err != nil {
		t.Fatal(err)
	}
	crashed, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		id, diskHash string
		want         bool
	}{
		{"agent", "old", true},
		{"agent", "new", true},
		{"agent", "edited", false},
		{"hook", "hook-h", true},
		{"unknown", "x", false},
	}
	for _, tt := range tests {
		if got := crashed.Owns(tt.id, tt.diskHash); got != tt.want {
			t.Errorf("Owns(%q, %q) = %v, want %v", tt.id, tt.diskHash, got, tt.want)
		}
	}
	if err := crashed.Finalize(dir, planned); err != nil {
		t.Fatal(err)
	}
	done, _ := Load(dir)
	if done.Pending != nil || len(done.Artifacts) != 2 || done.Owns("agent", "old") {
		t.Errorf("finalized manifest = %+v", done)
	}
}

func TestHashJSONIgnoresFormattingAndKeyOrder(t *testing.T) {
	a, err := HashJSON([]byte(`{"b": 1, "a": [1, 2]}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := HashJSON([]byte("{\n  \"a\": [1,2],\n  \"b\": 1\n}"))
	c, _ := HashJSON([]byte(`{"a": [2, 1], "b": 1}`))
	if a != b {
		t.Error("formatting changed the hash")
	}
	if a == c {
		t.Error("array order did not change the hash")
	}
	if HashBytes([]byte("x")) == HashBytes([]byte("y")) {
		t.Error("HashBytes collides")
	}
}
