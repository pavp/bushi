package engram

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pavp/bushi/internal/atomicfile"
)

// ModeFilePath is where engram keeps the protocol mode: ENGRAM_DATA_DIR when set, else ~/.engram.
func ModeFilePath(getenv func(string) string, home string) string {
	if dir := getenv("ENGRAM_DATA_DIR"); dir != "" {
		return filepath.Join(dir, "protocol-mode.json")
	}
	return filepath.Join(home, ".engram", "protocol-mode.json")
}

// RestoreMode sets slug back to previous in Engram's protocol-mode file, only while it is still slim:
// engram has no command that sets the mode without re-running setup. Other slugs are left untouched,
// and a file that is not a flat object of strings is refused unchanged.
func RestoreMode(file, slug, previous string) (restored bool, current string, err error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	modes := map[string]string{}
	if err := json.Unmarshal(data, &modes); err != nil {
		return false, "", fmt.Errorf("%s has an unexpected format: %v", file, err)
	}
	current = modes[slug]
	if current != "slim" {
		return false, current, nil
	}
	modes[slug] = previous
	out, err := json.MarshalIndent(modes, "", "  ")
	if err != nil {
		return false, current, err
	}
	if _, err := atomicfile.Write(file, append(out, '\n'), 0o644); err != nil {
		return false, current, err
	}
	return true, current, nil
}
