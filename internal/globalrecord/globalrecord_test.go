package globalrecord

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestDirDefaultsToDotBushiUnderHome(t *testing.T) {
	got, err := Dir(env(nil), "/home/u")
	if err != nil || got != "/home/u/.bushi" {
		t.Errorf("Dir = %q, %v; want /home/u/.bushi", got, err)
	}
}

func TestDirHonorsTheOverride(t *testing.T) {
	got, err := Dir(env(map[string]string{HomeEnv: "/tmp/b/"}), "/home/u")
	if err != nil || got != "/tmp/b" {
		t.Errorf("Dir = %q, %v; want /tmp/b", got, err)
	}
}

func TestDirRejectsARelativeOverrideAndAMissingHome(t *testing.T) {
	if _, err := Dir(env(map[string]string{HomeEnv: "rel/b"}), "/home/u"); err == nil {
		t.Error("relative override accepted")
	}
	if _, err := Dir(env(nil), ""); err == nil {
		t.Error("empty home accepted")
	}
}

func TestLoadMissingRecordIsEmpty(t *testing.T) {
	r, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if r.Schema != SchemaVersion || len(r.Installs) != 0 || r.Engram.Binary != nil || len(r.Engram.PreviousProtocolMode) != 0 {
		t.Errorf("empty record = %+v", r)
	}
}

func TestSaveThenLoadRoundTrips(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".bushi")
	r := New()
	r.Add("/c/one", "claude-code")
	r.Engram.PreviousProtocolMode = map[string]string{"claude-code": "full"}
	r.Engram.Binary = &EngramBinary{Method: MethodDownload, Path: "/h/.bushi/bin/engram", Hash: "abc"}
	if err := Save(dir, r); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("record mode = %o, want 600", info.Mode().Perm())
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Installs) != 1 || got.Installs[0] != (Install{ConfigDir: "/c/one", Runtime: "claude-code"}) {
		t.Errorf("installs = %+v", got.Installs)
	}
	if got.Engram.PreviousProtocolMode["claude-code"] != "full" || *got.Engram.Binary != *r.Engram.Binary {
		t.Errorf("engram = %+v", got.Engram)
	}
}

func TestAddIsIdempotentAndUpdatesTheRuntime(t *testing.T) {
	r := New()
	if !r.Add("/c/one", "claude-code") {
		t.Error("first Add reported no change")
	}
	if r.Add("/c/one/", "claude-code") {
		t.Error("same directory with a trailing slash added twice")
	}
	if !r.Add("/c/one", "other") || len(r.Installs) != 1 || r.Installs[0].Runtime != "other" {
		t.Errorf("runtime change = %+v", r.Installs)
	}
}

func TestRemoveDropsOnlyThatDirectory(t *testing.T) {
	r := New()
	r.Add("/c/one", "claude-code")
	r.Add("/c/two", "claude-code")
	if !r.Remove("/c/one/") || r.Remove("/c/one") {
		t.Error("Remove did not report the change exactly once")
	}
	if len(r.Installs) != 1 || r.Installs[0].ConfigDir != "/c/two" || !r.Has("/c/two") || r.Has("/c/one") {
		t.Errorf("installs = %+v", r.Installs)
	}
}

func TestLoadRefusesANewerSchemaAndCorruptData(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(Path(dir), []byte(`{"schema": 99}`), 0o600)
	if _, err := Load(dir); !errors.Is(err, ErrNewerSchema) {
		t.Errorf("newer schema err = %v", err)
	}
	os.WriteFile(Path(dir), []byte(`{not json`), 0o600)
	if _, err := Load(dir); !errors.Is(err, ErrCorrupt) {
		t.Errorf("corrupt err = %v", err)
	}
}

func TestErrorsNameTheFile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(Path(dir), []byte(`{"schema": 99}`), 0o600)
	_, err := Load(dir)
	if err == nil || !strings.Contains(err.Error(), Path(dir)) {
		t.Errorf("err = %v, want the path %s", err, Path(dir))
	}
}
