// Package engram owns Bushi's side of the Engram integration: finding, installing and recording the
// binary. The runtime adapter owns the per-agent setup and plugin details.
package engram

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/execrun"
)

// Floor is the oldest engram Bushi works with; below it install warns and continues. 3.7.0 is the
// first release whose setup accepts --allow-memory-writes, which the Claude adapter passes.
const Floor = "3.7.0"

const versionTimeout = 5 * time.Second

type Status string

const (
	Missing    Status = "missing"
	Current    Status = "current"
	BelowFloor Status = "below-floor"
	Unknown    Status = "unknown"
)

type Binary struct {
	Path    string
	Version string
	Status  Status
	Detail  string
	// MinVersion replaces Floor for a runtime that needs a later engram; empty means Floor.
	MinVersion string
}

// Needing judges b against floor instead of Floor.
func (b Binary) Needing(floor string) Binary {
	b.MinVersion = floor
	if b.Status == Current || b.Status == BelowFloor {
		b.Status = Current
		if less(parse(b.Version), parse(floor)) {
			b.Status = BelowFloor
		}
	}
	return b
}

var cleanVersion = regexp.MustCompile(`^engram v?(\d+)\.(\d+)\.(\d+)\s*$`)

// Detect finds engram on PATH and reads its version; a version that is not a clean X.Y.Z is unknown.
func Detect(ctx context.Context, run execrun.Runner, lookPath func(string) (string, error)) Binary {
	path, err := lookPath("engram")
	if err != nil {
		return Binary{Status: Missing}
	}
	res, err := run(ctx, []string{path, "version"}, versionTimeout)
	if err != nil {
		return Binary{Path: path, Status: Unknown, Detail: err.Error()}
	}
	m := cleanVersion.FindStringSubmatch(string(res.Stdout))
	if m == nil {
		return Binary{Path: path, Status: Unknown, Detail: fmt.Sprintf("unexpected output %q", string(res.Stdout))}
	}
	got := [3]int{atoi(m[1]), atoi(m[2]), atoi(m[3])}
	b := Binary{Path: path, Version: fmt.Sprintf("%d.%d.%d", got[0], got[1], got[2]), Status: Current}
	if less(got, parse(Floor)) {
		b.Status = BelowFloor
	}
	return b
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func parse(version string) [3]int {
	m := cleanVersion.FindStringSubmatch("engram " + version)
	return [3]int{atoi(m[1]), atoi(m[2]), atoi(m[3])}
}

func less(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// Finding reports the binary to install and doctor; Engram problems are warnings, never failures.
func (b Binary) Finding() check.Finding {
	floor := cmp.Or(b.MinVersion, Floor)
	f := check.Finding{ID: "engram-version", Level: check.Warn, Consumers: []check.Consumer{check.Install, check.Doctor}}
	switch b.Status {
	case Missing:
		f.Message = "engram is not on PATH, so Bushi runs without memory"
		f.Remedy = "run bushi install again to install engram, or put engram " + floor + " or later on PATH"
	case BelowFloor:
		f.Message = fmt.Sprintf("engram %s at %s is older than %s, the minimum Bushi supports", b.Version, b.Path, floor)
		f.Remedy = "upgrade engram with the tool that installed it (for example brew upgrade engram)"
	case Unknown:
		f.Message = fmt.Sprintf("could not read the engram version at %s (%s)", b.Path, b.Detail)
		f.Remedy = "check that engram version prints a version; Bushi needs " + floor + " or later"
	default:
		f.Level, f.Consumers = check.OK, []check.Consumer{check.Doctor}
		f.Message = fmt.Sprintf("engram %s at %s", b.Version, b.Path)
	}
	return f
}
