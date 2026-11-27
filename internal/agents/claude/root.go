package claude

import (
	"errors"
	"path/filepath"
)

type Root struct {
	Dir        string
	ClaudeJSON string
}

// ResolveRoot returns the absolute, symlink-resolved config directory, which also keys the install.
func ResolveRoot(getenv func(string) string, home string) (Root, error) {
	if configDir := getenv("CLAUDE_CONFIG_DIR"); configDir != "" {
		dir, err := resolve(configDir)
		if err != nil {
			return Root{}, err
		}
		return Root{Dir: dir, ClaudeJSON: filepath.Join(dir, ".claude.json")}, nil
	}
	if home == "" {
		return Root{}, errors.New("cannot locate the Claude Code config directory: CLAUDE_CONFIG_DIR is unset and the home directory is unknown")
	}
	realHome, err := resolve(home)
	if err != nil {
		return Root{}, err
	}
	return Root{Dir: filepath.Join(realHome, ".claude"), ClaudeJSON: filepath.Join(realHome, ".claude.json")}, nil
}

func resolve(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, nil
	}
	return abs, nil
}
