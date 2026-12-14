package doctor

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/risk"
)

// pendingFindings reports, for each worktree of dir's repository, the risk declarations whose command's post
// hook has not run. It reads without taking the file's lock, so it writes nothing; a directory outside a
// repository has no finding.
func pendingFindings(dir string) []check.Finding {
	out, err := exec.Command("git", "-C", dir, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return nil
	}
	var fs []check.Finding
	for _, line := range strings.Split(string(out), "\n") {
		wt, ok := strings.CutPrefix(line, "worktree ")
		if !ok {
			continue
		}
		gitDir, err := exec.Command("git", "-C", wt, "rev-parse", "--absolute-git-dir").Output()
		if err != nil {
			continue
		}
		fs = append(fs, pendingFinding(wt, strings.TrimSpace(string(gitDir))))
	}
	return fs
}

// pendingFinding warns once HEAD moved since an open entry started: its command's post hook never ran, as
// after a failed or interrupted command, and Bushi's state is off-limits to the agent, so only the user can
// remove the file.
func pendingFinding(wt, gitDir string) check.Finding {
	f := check.Finding{ID: "risk-pending", Level: check.OK, Consumers: doctorOnly}
	path := risk.PendingPath(gitDir)
	remedy := func(file string) string {
		return "if no Claude Code command is still running in " + wt + ", delete " + file + " from a terminal outside Claude Code"
	}
	if bad, err := risk.CheckPending(path); err != nil {
		f.Level, f.Message, f.Remedy = check.Warn, fmt.Sprintf("%s: the pending risk declarations cannot be read (%v)", wt, err), remedy(bad)
		return f
	}
	ps, _ := risk.LoadPending(path)
	reflog := reflogLines(gitDir)
	var open []string
	for _, p := range ps {
		if p.Until != 0 {
			continue
		}
		what := "undeclared"
		if !p.Undeclared {
			what = "none"
			if len(p.Items) > 0 {
				what = "item " + strings.Trim(strings.Join(strings.Fields(fmt.Sprint(p.Items)), ", "), "[]")
			}
		}
		var moved string
		switch {
		case p.Since > len(reflog) || p.Since > 0 && reflog[p.Since-1] != p.SinceAnchor:
			moved = "HEAD's reflog was rewritten since"
			f.Level = check.Warn
		default:
			n := len(reflog) - p.Since
			moved = fmt.Sprintf("HEAD moved %d time%s since %s", n, pluralS(n), anchorDate(p.SinceAnchor))
			if n > 0 {
				f.Level = check.Warn
			}
		}
		open = append(open, fmt.Sprintf("%s (%s, %s)", p.ID, what, moved))
	}
	if len(open) == 0 {
		f.Message = wt + ": no open pending risk declarations"
		return f
	}
	f.Message = fmt.Sprintf("%s: %d open pending risk declaration%s: %s", wt, len(open), pluralS(len(open)), strings.Join(open, "; "))
	if f.Level == check.Warn {
		f.Remedy = remedy(path)
	}
	return f
}

// reflogLines reads HEAD's reflog under gitDir, oldest first, as the hooks count it.
func reflogLines(gitDir string) []string {
	b, err := os.ReadFile(filepath.Join(gitDir, "logs", "HEAD"))
	if err != nil {
		return nil
	}
	var lines []string
	for _, l := range strings.Split(string(b), "\n") {
		meta, _, _ := strings.Cut(l, "\t")
		if len(strings.Fields(meta)) >= 2 {
			lines = append(lines, l)
		}
	}
	return lines
}

// anchorDate is the time of the reflog line an entry started after, which the line's committer fields carry.
func anchorDate(anchor string) string {
	meta, _, _ := strings.Cut(anchor, "\t")
	fields := strings.Fields(meta)
	if len(fields) < 2 {
		return "the reflog's start"
	}
	sec, err := strconv.ParseInt(fields[len(fields)-2], 10, 64)
	if err != nil {
		return "an undated reflog line"
	}
	return time.Unix(sec, 0).UTC().Format("2006-01-02 15:04 UTC")
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
