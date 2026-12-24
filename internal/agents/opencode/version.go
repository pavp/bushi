package opencode

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/execrun"
)

// MinVersion is the oldest OpenCode release install accepts: the plugin hooks Bushi uses were proven on 2.6.
const MinVersion = "2.6.0"

// testedLine is the newest release line Bushi was tried on; doctor and install warn above it.
const testedLine = "2.6"

// InstallCommand installs or updates OpenCode.
const InstallCommand = "npm install -g @opencode/cli@latest"

const updateRemedy = "run " + InstallCommand

// versionTimeout is long because a cold start of opencode is slow; it only bounds a wrapper that never answers.
const versionTimeout = 15 * time.Second

// CommandVersion runs opencode --version.
func CommandVersion(ctx context.Context) (string, error) {
	res, err := execrun.Exec(ctx, []string{"opencode", "--version"}, versionTimeout)
	return string(res.Stdout), err
}

// Preflight refuses an install when OpenCode is missing, unreadable or older than MinVersion; Bushi never installs it.
func (a Adapter) Preflight() error {
	if v := a.readVersion(); v.problem != "" {
		return fmt.Errorf("%s; %s, then run this install again", v.problem, v.remedy)
	}
	return nil
}

// Installed is the OpenCode release on this machine, empty when it cannot be read.
func (a Adapter) Installed() string { return a.readVersion().String() }

// Usable is the OpenCode release on this machine and why Bushi cannot use it, empty when it can.
func (a Adapter) Usable() (release, problem string) {
	v := a.readVersion()
	return v.String(), v.problem
}

// versionLine is the whole answer of a release: 1.x prints the number alone and 2.x puts its name before it.
var versionLine = regexp.MustCompile(`^(?:opencode )?v?(\d+)\.(\d+)\.(\d+)$`)

// version is the installed OpenCode release, or why Bushi cannot use it and what to do.
type version struct {
	number          []int
	problem, remedy string
}

func (v version) String() string {
	if v.number == nil {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", v.number[0], v.number[1], v.number[2])
}

func (v version) newerThanTested() bool {
	tested, _ := parseVersion(testedLine + ".0")
	return slices.Compare(v.number[:2], tested[:2]) > 0
}

func (a Adapter) readVersion() version {
	out, err := a.Version(context.Background())
	if err != nil {
		return version{problem: fmt.Sprintf("could not run opencode --version (%v)", err), remedy: "to install or update OpenCode, " + updateRemedy}
	}
	have, ok := parseVersion(out)
	if !ok {
		return version{problem: fmt.Sprintf("could not read an OpenCode release from %q", shorten(strings.TrimSpace(out))),
			remedy: "check that opencode --version prints a release, " + MinVersion + " or later"}
	}
	v := version{number: have}
	if floor, _ := parseVersion(MinVersion); slices.Compare(have, floor) < 0 {
		v.problem, v.remedy = fmt.Sprintf("OpenCode %s is older than %s, the oldest version Bushi supports", v, MinVersion), updateRemedy
	}
	return v
}

func parseVersion(s string) ([]int, bool) {
	m := versionLine.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return nil, false
	}
	v := make([]int, 3)
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

// shorten keeps a wrapper's long output from filling the refusal.
func shorten(s string) string {
	if r := []rune(s); len(r) > 100 {
		return string(r[:100]) + "…"
	}
	return s
}
