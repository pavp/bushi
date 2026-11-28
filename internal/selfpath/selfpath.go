package selfpath

import (
	"os"
	"path/filepath"
	"strings"
)

// Stable returns the path bushi was invoked by (for brew, the prefix bin symlink) instead of the
// symlink-resolved executable, so stored hook commands survive an upgrade that moves the real file.
// It falls back to executable when the invocation cannot be shown to be the same file.
func Stable(arg0, executable string, lookPath func(string) (string, error)) string {
	candidate := arg0
	if !strings.ContainsRune(arg0, filepath.Separator) {
		p, err := lookPath(arg0)
		if err != nil {
			return executable
		}
		candidate = p
	}
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return executable
	}
	want, err := os.Stat(executable)
	if err != nil {
		return executable
	}
	got, err := os.Stat(abs)
	if err != nil || !os.SameFile(got, want) {
		return executable
	}
	return abs
}
