package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/pavp/bushi/internal/execrun"
)

// Exit codes of bushi upgrade; unknown (offline, rate limited) and manual stay apart from failed.
const (
	ExitOK      = 0
	ExitFailed  = 1
	ExitUnknown = 3
	ExitManual  = 4
)

type Deps struct {
	HTTP *http.Client
	Run  execrun.Runner
	// Stream runs the brew commands that replace bushi or refresh its tap, whose output Apply shows.
	Stream   execrun.Streamer
	LookPath func(string) (string, error)
	Writable func(dir string) bool
	Repo     string
	// Version is the running bushi's build version; Resolved its symlink-resolved path, the file a
	// release download replaces; Stable the path it is invoked by, which brew repoints.
	Version  string
	Resolved string
	Stable   string
	GOOS     string
	GOARCH   string
}

// EngramUpdate is a newer engram release that bushi upgrade would install.
type EngramUpdate struct{ From, To string }

type Report struct {
	// Engram is set when engram has a newer release, whether or not bushi has one.
	Engram    *EngramUpdate
	Version   string
	Installed Installed
	Latest    Version
	// BrewTarget is what brew would install, set only for a brew install whose info was readable.
	BrewTarget *Version
}

// Available reports whether the latest release is newer than the running release build.
func (r Report) Available() bool {
	cur, ok := ParseVersion(r.Version)
	return ok && cur.Less(r.Latest)
}

// Newer reports whether the running release build is newer than the latest release.
func (r Report) Newer() bool {
	cur, ok := ParseVersion(r.Version)
	return ok && r.Latest.Less(cur)
}

// Check finds the latest release and how this bushi would be replaced; it writes nothing.
func Check(ctx context.Context, d Deps) (Report, error) {
	r := Report{Version: d.Version, Installed: DetectMethod(d.Resolved, d.Version, d.LookPath, d.Writable)}
	tag, err := LatestTag(ctx, d.HTTP, d.Repo)
	if err != nil {
		return r, err
	}
	r.Latest, _ = ParseVersion(tag)
	if r.Installed.Method == Brew {
		if v, err := BrewTarget(ctx, d.Run, r.Installed.Brew, Formula); err == nil {
			r.BrewTarget = &v
		}
	}
	return r, nil
}

func methodName(m Method) string {
	switch m {
	case Brew:
		return "brew"
	case Release:
		return "release download"
	}
	return "manual install"
}

// writeHead prints what both --check and --dry-run report, returning the exit code when it is final.
func writeHead(w io.Writer, r Report, err error) (int, bool) {
	fmt.Fprintf(w, "bushi %s (%s at %s)\n", r.Version, methodName(r.Installed.Method), r.Installed.Resolved)
	if r.Installed.Method == Manual {
		fmt.Fprintf(w, "bushi upgrade cannot replace this bushi: %s\n  run: %s\n", r.Installed.Reason, r.Installed.Command)
	}
	if errors.Is(err, ErrUnknown) {
		fmt.Fprintf(w, "%v; nothing changed\n", err)
		return ExitUnknown, true
	}
	if err != nil {
		fmt.Fprintf(w, "could not verify the latest release (%v); nothing changed\n", err)
		return ExitFailed, true
	}
	if r.BrewTarget != nil && r.BrewTarget.Less(r.Latest) {
		fmt.Fprintf(w, "brew offers %s; the formula lags release %s, so brew installs %s\n", r.BrewTarget, r.Latest, r.BrewTarget)
	}
	return ExitOK, false
}

func WriteCheck(w io.Writer, r Report, err error) int {
	if code, done := writeHead(w, r, err); done {
		return code
	}
	switch {
	case r.Available() && r.Installed.Method == Manual:
		fmt.Fprintf(w, "%s is available; upgrade by hand with the command above\n", r.Latest)
	case r.Available():
		fmt.Fprintf(w, "%s is available: run bushi upgrade\n", r.Latest)
	case r.Newer():
		fmt.Fprintln(w, newerLine(r))
	case r.Installed.Method != Manual:
		fmt.Fprintf(w, "bushi %s is the latest release\n", r.Version)
	}
	if r.Engram != nil {
		fmt.Fprintf(w, "engram %s is available (installed %s): run bushi upgrade\n", r.Engram.To, r.Engram.From)
	}
	return finalCode(r)
}

// WriteDryRun prints the steps bushi upgrade would take for the installs the global record lists,
// naming the ones it would skip because their hooks run another bushi.
func WriteDryRun(w io.Writer, r Report, err error, installs []string, skipped []Skipped) int {
	if code, done := writeHead(w, r, err); done {
		return code
	}
	switch {
	case r.Installed.Method == Manual:
		fmt.Fprintln(w, "would not replace bushi")
	case r.Newer():
		fmt.Fprintf(w, "%s; would not replace it\n", newerLine(r))
	case !r.Available():
		fmt.Fprintf(w, "bushi %s is the latest release; would not replace it\n", r.Version)
	case r.Installed.Method == Brew:
		fmt.Fprintf(w, "would replace bushi %s with brew upgrade %s\n", r.Version, Formula)
	default:
		fmt.Fprintf(w, "would replace bushi %s with %s from the release download\n", r.Version, r.Latest)
	}
	for _, dir := range installs {
		fmt.Fprintf(w, "would converge %s\n", dir)
	}
	for _, s := range skipped {
		fmt.Fprintf(w, "would skip %s: %s %s\n", s.Dir, s.Runs(), s.Binary)
	}
	fmt.Fprintln(w, "dry run: nothing changed")
	return finalCode(r)
}

// finalCode gives --check and --dry-run the code Apply gives the same install.
func finalCode(r Report) int {
	if r.Installed.Method == Manual {
		return ExitManual
	}
	return ExitOK
}

func newerLine(r Report) string {
	return fmt.Sprintf("bushi %s is newer than the latest release %s", r.Version, r.Latest)
}
