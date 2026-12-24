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

const updateRemedy = "run npm install -g @opencode/cli@latest"

// versionTimeout is long because a cold start of opencode is slow; it only bounds a wrapper that never answers.
const versionTimeout = 15 * time.Second

// CommandVersion runs opencode --version.
func CommandVersion(ctx context.Context) (string, error) {
	res, err := execrun.Exec(ctx, []string{"opencode", "--version"}, versionTimeout)
	return string(res.Stdout), err
}

// Preflight refuses an install when OpenCode is missing, unreadable or older than MinVersion; Bushi never installs it.
func (a Adapter) Preflight() error {
	if problem, remedy := a.versionProblem(); problem != "" {
		return fmt.Errorf("%s; %s, then run this install again", problem, remedy)
	}
	return nil
}

// versionLine is the whole answer of a release: 1.x prints the number alone and 2.x puts its name before it.
var versionLine = regexp.MustCompile(`^(?:opencode )?v?(\d+)\.(\d+)\.(\d+)$`)

// versionProblem says why the installed OpenCode cannot take Bushi and what to do, or nothing when it can.
func (a Adapter) versionProblem() (problem, remedy string) {
	out, err := a.Version(context.Background())
	if err != nil {
		return fmt.Sprintf("could not run opencode --version (%v)", err), "to install or update OpenCode, " + updateRemedy
	}
	have, ok := parseVersion(out)
	if !ok {
		return fmt.Sprintf("could not read an OpenCode release from %q", shorten(strings.TrimSpace(out))),
			"check that opencode --version prints a release, " + MinVersion + " or later"
	}
	if floor, _ := parseVersion(MinVersion); slices.Compare(have, floor) < 0 {
		return fmt.Sprintf("OpenCode %d.%d.%d is older than %s, the oldest version Bushi supports", have[0], have[1], have[2], MinVersion), updateRemedy
	}
	return "", ""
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
