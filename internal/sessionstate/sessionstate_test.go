package sessionstate

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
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

func TestOnlyOneOfSeveralCallsClaims(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for round := range 20 {
		session := string(rune('a' + round))
		var won atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if ok, err := Claim(dir, "rules", session, now); err != nil {
					t.Error(err)
				} else if ok {
					won.Add(1)
				}
			}()
		}
		close(start)
		wg.Wait()
		if n := won.Load(); n != 1 {
			t.Fatalf("round %d: %d calls claimed", round, n)
		}
	}
	if err := Put(dir, "rules", "put", "v", now); err != nil {
		t.Fatal(err)
	}
	if ok, err := Claim(dir, "rules", "put", now); ok || err != nil {
		t.Errorf("a stored value was claimed: %v, %v", ok, err)
	}
	if err := os.Mkdir(filepath.Join(dir, "bushi", "rules", "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if ok, err := Claim(dir, "rules", "dir", now); ok || err == nil {
		t.Errorf("a directory in the record's place: %v, %v", ok, err)
	}
}
