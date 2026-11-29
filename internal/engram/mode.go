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
	modes, err := readModes(file)
	if err != nil {
		return false, "", err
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

// ReadMode returns slug's mode in Engram's protocol-mode file, "" when the file or the slug is missing.
func ReadMode(file, slug string) (string, error) {
	modes, err := readModes(file)
	return modes[slug], err
}

func readModes(file string) (map[string]string, error) {
	modes := map[string]string{}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return modes, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &modes); err != nil {
		return nil, fmt.Errorf("%s has an unexpected format: %v", file, err)
	}
	return modes, nil
}
