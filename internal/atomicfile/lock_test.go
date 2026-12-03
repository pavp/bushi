package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLockHoldsASecondHolderUntilTheFirstUnlocks(t *testing.T) {
	file := filepath.Join(t.TempDir(), "missing", "state.json")
	unlock, err := Lock(file)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan struct{})
	go func() {
		second, err := Lock(file)
		if err != nil {
			t.Error(err)
		} else {
			second()
		}
		close(got)
	}()
	select {
	case <-got:
		t.Fatal("a second Lock was granted while the first was held")
	case <-time.After(200 * time.Millisecond):
	}
	unlock()
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("a second Lock was not granted after the first unlocked")
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("Lock created the file it guards")
	}
}
