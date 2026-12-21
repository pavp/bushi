package pi

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ResolveDir returns the absolute, symlink-resolved Pi agent directory, read as Pi reads it.
func ResolveDir(getenv func(string) string, home string) (string, error) {
	if dir := getenv("PI_CODING_AGENT_DIR"); dir != "" {
		return resolve(expandTilde(dir, home))
	}
	if home == "" {
		return "", errors.New("cannot locate the Pi agent directory: PI_CODING_AGENT_DIR is unset and the home directory is unknown")
	}
	realHome, err := resolve(home)
	if err != nil {
		return "", err
	}
	return filepath.Join(realHome, ".pi", "agent"), nil
}

// expandTilde reads a leading ~ as Pi does in PI_CODING_AGENT_DIR and in package paths.
func expandTilde(path, home string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[1:])
	}
	return path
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

// Preflight refuses an install when Pi is missing, unreadable or older than MinVersion; Bushi never installs Pi.
func (a Adapter) Preflight() error {
	if problem, remedy := a.versionProblem(); problem != "" {
		return fmt.Errorf("%s; %s, then run this install again", problem, remedy)
	}
	return nil
}

const versionTimeout = 3 * time.Second

// CommandVersion runs pi --version with a short timeout.
func CommandVersion(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pi", "--version").Output()
	return string(out), err
}

var semver = regexp.MustCompile(`\b(\d+)\.(\d+)\.(\d+)\b`)

func parseVersion(s string) ([3]int, bool) {
	m := semver.FindStringSubmatch(s)
	if m == nil {
		return [3]int{}, false
	}
	var v [3]int
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

func less(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}
