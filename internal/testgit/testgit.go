// Package testgit helps test packages that spawn many git processes.
package testgit

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// PreferReal puts the active developer directory's git first on PATH on macOS. /usr/bin/git is an xcrun
// shim that resolves the developer directory on every call, which doubles the cost of each git process.
// Call it from TestMain, before any test runs.
func PreferReal() {
	if runtime.GOOS != "darwin" {
		return
	}
	if git, err := exec.LookPath("git"); err == nil && git != "/usr/bin/git" {
		return
	}
	out, err := exec.Command("xcrun", "-f", "git").Output()
	if err != nil {
		return
	}
	os.Setenv("PATH", filepath.Dir(strings.TrimSpace(string(out)))+string(os.PathListSeparator)+os.Getenv("PATH"))
}
