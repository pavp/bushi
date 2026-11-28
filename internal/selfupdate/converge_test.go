package selfupdate

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestConvergeAllContinuesPastAFailedDirectory(t *testing.T) {
	var out bytes.Buffer
	var seen []string
	failed := ConvergeAll(&out, []string{"/a", "/b", "/c"}, func(dir string) error {
		seen = append(seen, dir)
		if dir == "/b" {
			return errors.New("another bushi run holds the lock")
		}
		return nil
	})
	if failed != 1 || strings.Join(seen, ",") != "/a,/b,/c" {
		t.Errorf("failed = %d, seen = %v", failed, seen)
	}
	for _, w := range []string{"converged /a", "failed /b: another bushi run holds the lock", "converged /c"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("missing %q in:\n%s", w, out.String())
		}
	}
}
