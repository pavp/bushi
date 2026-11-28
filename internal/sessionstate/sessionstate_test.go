package sessionstate

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGetPutAndPrune(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	if _, ok, err := Get(dir, "stop", "a"); ok || err != nil {
		t.Fatalf("empty: ok %v, err %v", ok, err)
	}
	if err := Put(dir, "stop", "a", "v1", now); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := Get(dir, "stop", "a"); v != "v1" || !ok || err != nil {
		t.Errorf("Get = %q, %v, %v", v, ok, err)
	}
	old := filepath.Join(dir, "bushi", "stop", "a")
	if err := os.Chtimes(old, now.Add(-8*24*time.Hour), now.Add(-8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := Put(dir, "stop", "b", "v2", now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("a week-old value survived a new session: %v", err)
	}
	if err := Put(dir, "stop", "../x", "v", now); err == nil {
		t.Error("accepted a session id with a path")
	}
}
