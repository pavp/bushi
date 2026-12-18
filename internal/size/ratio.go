package size

import (
	"fmt"
	"slices"
	"strings"
)

const (
	// ratioWindow is how many recent first-parent commits TestRatio reads.
	ratioWindow = 20
	// ratioMinUsable is how many of them must change source lines before the ratio counts as measured.
	ratioMinUsable = 5
)

// Ratio is the quartiles of the per-commit ratio of changed test lines to changed source lines.
type Ratio struct {
	Q1, Median, Q3 float64
	Usable         int // commits that changed source lines
}

// Measured reports whether enough commits changed source lines for the quartiles to mean something.
func (r Ratio) Measured() bool { return r.Usable >= ratioMinUsable }

// TestRatio reads the last 20 first-parent commits of ref except the root, counts each one's lines
// against its first parent as MeasureLines does (a merge commit is the whole merged branch as one
// unit), and returns the quartiles, with linear interpolation, of tests over source across the
// commits that changed source lines. Documentation lines are not source: tests are not written for them.
func TestRatio(repo, ref string) (Ratio, error) {
	commits, err := git(repo, "rev-list", "--first-parent", "--parents", fmt.Sprintf("--max-count=%d", ratioWindow), "--end-of-options", ref, "--")
	if err != nil {
		return Ratio{}, err
	}
	var ratios []float64
	for _, row := range strings.Split(commits, "\n") {
		hashes := strings.Fields(row)
		if len(hashes) < 2 {
			continue // the root commit has no parent to measure against
		}
		n, err := measure(repo, hashes[1]+".."+hashes[0])
		if err != nil {
			return Ratio{}, err
		}
		if src := n.Total - n.Tests - n.Docs; src > 0 {
			ratios = append(ratios, float64(n.Tests)/float64(src))
		}
	}
	if len(ratios) == 0 {
		return Ratio{}, nil
	}
	slices.Sort(ratios)
	return Ratio{quantile(ratios, 0.25), quantile(ratios, 0.5), quantile(ratios, 0.75), len(ratios)}, nil
}

// quantile is the q-th quantile of sorted values, interpolating between neighbours.
func quantile(sorted []float64, q float64) float64 {
	pos := q * float64(len(sorted)-1)
	lo := int(pos)
	if lo+1 >= len(sorted) {
		return sorted[lo]
	}
	return sorted[lo] + (pos-float64(lo))*(sorted[lo+1]-sorted[lo])
}

// Line is the one instruction line that tells the model how to forecast tests; ref names the branch the
// ratio was read from.
func (r Ratio) Line(ref string) string {
	if !r.Measured() {
		return fmt.Sprintf("Test:source ratio not measured (fewer than %d commits of %s with source changes); forecast tests at 1.5-3.5 times the source lines until it is, and passive docs as a docs range.", ratioMinUsable, ref)
	}
	return fmt.Sprintf("Forecast tests at %.1f-%.1f times the source lines (test:source ratio over the last %d commits of %s, median %.1f); give each item a source range and a test range, plus a docs range for passive docs, not multiplied by the ratio.", r.Q1, r.Q3, ratioWindow, ref, r.Median)
}
