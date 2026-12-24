package opencode

import (
	"errors"
	"path/filepath"
)

// ResolveDir returns the absolute, symlink-resolved OpenCode config directory, looked up as OpenCode does.
func ResolveDir(getenv func(string) string, home string) (string, error) {
	if dir := getenv("OPENCODE_CONFIG_DIR"); dir != "" {
		return resolve(dir)
	}
	base := getenv("XDG_CONFIG_HOME")
	if base == "" {
		if home == "" {
			return "", errors.New("cannot locate the OpenCode config directory: OPENCODE_CONFIG_DIR and XDG_CONFIG_HOME are unset and the home directory is unknown")
		}
		base = filepath.Join(home, ".config")
	}
	return resolve(filepath.Join(base, "opencode"))
}

// resolve follows the links of the part of path that exists, so the directory has the same name before
// and after OpenCode first creates it.
func resolve(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	missing := ""
	for dir := abs; ; dir = filepath.Dir(dir) {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(real, missing), nil
		}
		if dir == filepath.Dir(dir) {
			return abs, nil
		}
		missing = filepath.Join(filepath.Base(dir), missing)
	}
}
