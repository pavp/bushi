package pi

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

// ResolveDir returns the absolute, symlink-resolved Pi agent directory, read as Pi reads it.
func ResolveDir(getenv func(string) string, home string) (string, error) {
	if dir := getenv("PI_CODING_AGENT_DIR"); dir != "" {
		return resolve(dir)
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
	out, err := a.Version(context.Background())
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("pi is not installed or not on PATH; install it with %s, then run this install again", InstallCommand)
	}
	if err != nil {
		return fmt.Errorf("cannot read the Pi version (pi --version: %v); check that pi runs, then run this install again", err)
	}
	have, ok := parseVersion(out)
	if !ok {
		return fmt.Errorf("cannot read the Pi version from %q; check that pi runs, then run this install again", out)
	}
	floor, _ := parseVersion(MinVersion)
	if less(have, floor) {
		return fmt.Errorf("pi %d.%d.%d is older than %s, the oldest version Bushi supports; run pi update, then run this install again", have[0], have[1], have[2], MinVersion)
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
