package backstop

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestObserveWarnsOncePerCrossing(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	steps := []struct {
		tokens int
		want   bool
	}{{100_000, false}, {150_000, true}, {160_000, false}, {90_000, false}, {151_000, true}}
	for i, s := range steps {
		got, err := Observe(dir, "s-1", s.tokens, 150, now)
		if err != nil {
			t.Fatal(err)
		}
		if got != s.want {
			t.Errorf("step %d (%d tokens): warned %v, want %v", i, s.tokens, got, s.want)
		}
	}
	if err := Rearm(dir, "s-1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := Observe(dir, "s-1", 151_000, 150, now); !got {
		t.Error("no warning after a re-arm")
	}
	if got, _ := Observe(dir, "s-2", 151_000, 150, now); !got {
		t.Error("another session shares the warned state")
	}
}

func TestRejectsASessionIDThatIsNotAFileName(t *testing.T) {
	if _, err := Observe(t.TempDir(), "../x", 1, 1, time.Now()); err == nil {
		t.Error("accepted a session id with a path")
	}
	if err := Rearm(t.TempDir(), ""); err == nil {
		t.Error("accepted an empty session id")
	}
}

func TestPrunesOldSessions(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	if _, err := Observe(dir, "old", 1, 150, now); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "bushi", "backstop", "old.json")
	if err := os.Chtimes(old, now.Add(-8*24*time.Hour), now.Add(-8*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := Observe(dir, "new", 1, 150, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("an 8-day-old session state survived: %v", err)
	}
}
