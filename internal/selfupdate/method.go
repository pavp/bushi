package selfupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/pavp/bushi/internal/execrun"
)

const (
	Formula = "pavp/tap/bushi"

	brewTimeout    = 10 * time.Minute
	versionTimeout = 5 * time.Second

	installHint = "brew install " + Formula + ", or install.sh from " + Repo + "/releases"
)

type Method string

const (
	Brew    Method = "brew"
	Release Method = "release"
	// Manual means Bushi only prints the command; it never escalates with sudo.
	Manual Method = "manual"
)

type Installed struct {
	Method   Method
	Resolved string
	Brew     string
	Reason   string
	Command  string
}

// DetectMethod decides how to replace the binary from its symlink-resolved path.
func DetectMethod(resolved, version string, lookPath func(string) (string, error), writable func(dir string) bool) Installed {
	in := Installed{Resolved: resolved}
	manual := func(reason, command string) Installed {
		in.Method, in.Reason, in.Command = Manual, reason, command
		return in
	}
	if _, ok := ParseVersion(version); !ok {
		return manual(fmt.Sprintf("this is a development build (version %s)", version), installHint)
	}
	if i := strings.Index(resolved, "/Cellar/bushi/"); i >= 0 {
		brew := filepath.Join(resolved[:i], "bin", "brew")
		if _, err := os.Stat(brew); err != nil {
			if brew, err = lookPath("brew"); err != nil {
				return manual("bushi was installed with brew, but brew is not on PATH", "brew upgrade "+Formula)
			}
		}
		in.Method, in.Brew = Brew, brew
		return in
	}
	switch {
	case strings.Contains(resolved, "/nix/store/"):
		return manual("bushi is managed by nix", "upgrade it with nix")
	case strings.Contains(resolved, "/mise/"):
		return manual("bushi is managed by mise", "mise upgrade bushi")
	}
	if !writable(filepath.Dir(resolved)) {
		return manual(fmt.Sprintf("Bushi cannot write %s", filepath.Dir(resolved)), "reinstall with install.sh into a directory you own, or "+installHint)
	}
	in.Method = Release
	return in
}

// Writable reports whether the current user may create files in dir.
func Writable(dir string) bool {
	const wOK = 0x2 // W_OK from unistd.h; package syscall does not export it
	return syscall.Access(dir, wOK) == nil
}

func BrewUpgrade(ctx context.Context, run execrun.Runner, brew string) error {
	_, err := run(ctx, []string{brew, "upgrade", Formula}, brewTimeout)
	return err
}

func BrewUpdate(ctx context.Context, run execrun.Runner, brew string) error {
	_, err := run(ctx, []string{brew, "update"}, brewTimeout)
	return err
}

// BrewRefresh updates brew's taps and re-reads formula's version; brew only fetches a tap on its own
// schedule, so a release can sit in the tap's remote while brew still offers the old one.
func BrewRefresh(ctx context.Context, run execrun.Runner, brew, formula string) (Version, error) {
	return brewRefresh(ctx, run, run, brew, formula)
}

// brewRefresh runs brew update with update and brew info with info, so a caller can show the one's output and not the other's.
func brewRefresh(ctx context.Context, update, info execrun.Runner, brew, formula string) (Version, error) {
	if err := BrewUpdate(ctx, update, brew); err != nil {
		return Version{}, fmt.Errorf("brew update failed: %w", err)
	}
	return BrewTarget(ctx, info, brew, formula)
}

// BrewTarget is the version brew would install for formula, which can lag the latest release.
func BrewTarget(ctx context.Context, run execrun.Runner, brew, formula string) (Version, error) {
	res, err := run(ctx, []string{brew, "info", "--json=v2", formula}, brewTimeout)
	if err != nil {
		return Version{}, err
	}
	var info struct {
		Formulae []struct {
			Versions struct {
				Stable string `json:"stable"`
			} `json:"versions"`
		} `json:"formulae"`
	}
	if err := json.Unmarshal(res.Stdout, &info); err != nil || len(info.Formulae) == 0 {
		return Version{}, fmt.Errorf("unreadable brew info for %s", formula)
	}
	v, ok := ParseVersion(info.Formulae[0].Versions.Stable)
	if !ok {
		return Version{}, fmt.Errorf("brew offers %s %q, not X.Y.Z", formula, info.Formulae[0].Versions.Stable)
	}
	return v, nil
}

// VersionOf runs "<path> version" and requires a clean release version.
func VersionOf(ctx context.Context, run execrun.Runner, path string) (Version, error) {
	res, err := run(ctx, []string{path, "version"}, versionTimeout)
	if err != nil {
		return Version{}, err
	}
	out := strings.TrimSpace(string(res.Stdout))
	v, ok := ParseVersion(strings.TrimPrefix(out, "bushi "))
	if !ok {
		return Version{}, fmt.Errorf("%s version printed %q, not a release version", path, out)
	}
	return v, nil
}
