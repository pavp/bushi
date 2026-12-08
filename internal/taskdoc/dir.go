package taskdoc

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
)

// Dir is where task documents live, relative to the repository root.
const Dir = ".bushi/tasks"

// CheckDir validates every task document in dir; a missing dir holds none.
func CheckDir(dir string) (map[string]Result, error) { return CheckDirWith(dir, DefaultLimits()) }

// CheckDirWith validates like CheckDir, with the size warnings at lim.
func CheckDirWith(dir string, lim Limits) (map[string]Result, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}
	results := map[string]Result{}
	byBranch := map[string][]string{}
	for _, p := range paths {
		src, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		results[p] = CheckWith(strings.TrimSuffix(filepath.Base(p), ".md"), src, lim)
		if b := FrontmatterValue(src, "branch"); b != "" {
			byBranch[b] = append(byBranch[b], p)
		}
	}
	for branch, ps := range byBranch {
		if len(ps) < 2 {
			continue
		}
		sort.Strings(ps)
		for _, p := range ps {
			r := results[p]
			r.errorf(1, "branch %s also belongs to %s; keep one task document per feature branch, or archive the finished one with bushi task archive <name> (%s)", branch, strings.Join(others(ps, p), ", "), strings.Join(names(ps), ", "))
			results[p] = r
		}
	}
	return results, nil
}

func names(paths []string) []string {
	var out []string
	for _, p := range paths {
		out = append(out, strings.TrimSuffix(filepath.Base(p), ".md"))
	}
	return out
}

func others(all []string, self string) []string {
	var out []string
	for _, p := range all {
		if p != self {
			out = append(out, filepath.Base(p))
		}
	}
	return out
}

// FrontmatterValue returns the value of key in src's frontmatter, or "" when absent.
func FrontmatterValue(src []byte, key string) string {
	lines := strings.Split(string(src), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for _, l := range lines[1:] {
		if strings.TrimSpace(l) == "---" {
			break
		}
		if v, ok := strings.CutPrefix(l, key+":"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

type SliceRow struct {
	Number int
	Name   string
	// Start is the commit the slice starts at, empty until the slice starts.
	Start string
	// Forecast is the row's own <low>-<high> forecast, empty when the row has none.
	Forecast string
	// Budget is the row's own budget=<n> or budget=exception value, empty when the row has none.
	Budget string
}

// SliceRows returns the frontmatter's slices rows, "<number> <name> <tasks> [<start sha>] [<low>-<high>]
// [budget=<n>]", the sha and the forecast in either order. A row whose tail holds a token this parser does not
// know keeps the tokens it does, so a document written for a later grammar keeps its rows; the validator
// still reports it.
func SliceRows(src []byte) []SliceRow {
	var out []SliceRow
	for _, f := range sliceFields(src) {
		row, _, ok := rowTail(f.fields[3:])
		if !ok {
			row = knownTokens(f.fields[3:])
		}
		row.Number, row.Name = f.n, f.fields[1]
		out = append(out, row)
	}
	return out
}

// rowTail places the fields after a slice row's tasks: a start sha and a forecast range in either order,
// then budget=. ok is false when they fit no such shape; a lone field that is neither a sha nor a range is
// a placeholder the row keeps without a start, which the validator reports.
func rowTail(rest []string) (row SliceRow, hasBudget, ok bool) {
	if k := len(rest) - 1; k >= 0 && strings.HasPrefix(rest[k], budgetToken) {
		row.Budget, rest, hasBudget = strings.TrimPrefix(rest[k], budgetToken), rest[:k], true
	}
	switch len(rest) {
	case 0:
	case 1:
		if rangeVal.MatchString(rest[0]) {
			row.Forecast = rest[0]
		} else if sha.MatchString(rest[0]) {
			row.Start = rest[0]
		}
	case 2:
		start, forecast := rest[0], rest[1]
		if rangeVal.MatchString(start) {
			start, forecast = forecast, start
		}
		if !sha.MatchString(start) || !rangeVal.MatchString(forecast) {
			return row, hasBudget, false
		}
		row.Start, row.Forecast = start, forecast
	default:
		return row, hasBudget, false
	}
	return row, hasBudget, true
}

// knownTokens takes the first start sha and forecast range from a tail rowTail cannot place, and budget= only
// in its place at the end: a malformed row never raises its slice's budget.
func knownTokens(rest []string) (row SliceRow) {
	if k := len(rest) - 1; k >= 0 && strings.HasPrefix(rest[k], budgetToken) {
		row.Budget, rest = strings.TrimPrefix(rest[k], budgetToken), rest[:k]
	}
	for _, tok := range rest {
		switch {
		case rangeVal.MatchString(tok) && row.Forecast == "":
			row.Forecast = tok
		case sha.MatchString(tok) && row.Start == "":
			row.Start = tok
		}
	}
	return row
}

const budgetToken = "budget="

// SliceBudget returns the budget row is measured against: its own budget= value, else the document's budget.
func SliceBudget(src []byte, row SliceRow) string {
	if row.Budget != "" {
		return row.Budget
	}
	return FrontmatterValue(src, "budget")
}

// Publish returns when the task's PRs open: the publish value, or when it is empty, substack while
// substacks lists cuts and end otherwise.
func Publish(src []byte) string {
	if v := FrontmatterValue(src, "publish"); v != "" {
		return v
	}
	if _, ok := SubstackCuts(FrontmatterValue(src, "substacks"), len(SliceRows(src))); ok {
		return "substack"
	}
	return "end"
}

// SliceTaskOrder returns the task IDs of the slices rows, in slice order.
func SliceTaskOrder(src []byte) []string {
	var out []string
	for _, ids := range SliceTasks(src) {
		out = append(out, ids...)
	}
	return out
}

// SliceTasks returns the task IDs of each slices row, in slice order.
func SliceTasks(src []byte) [][]string {
	var out [][]string
	for _, f := range sliceFields(src) {
		out = append(out, strings.Split(f.fields[2], ","))
	}
	return out
}

type sliceRow struct {
	n      int
	fields []string
}

func sliceFields(src []byte) []sliceRow {
	lines := strings.Split(string(src), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return nil
	}
	var out []sliceRow
	inSlices := false
	for _, l := range lines[1:] {
		if strings.TrimSpace(l) == "---" {
			break
		}
		if m := sliceLine.FindStringSubmatch(l); m != nil && inSlices {
			f := strings.Fields(m[1])
			n, err := strconv.Atoi(f[0])
			if err == nil && len(f) >= 3 {
				out = append(out, sliceRow{n, f})
			}
			continue
		}
		inSlices = strings.HasPrefix(l, "slices:")
	}
	return out
}

// SliceNumber returns n for a chain slice branch <feature>-<n>-<slug> of feature.
func SliceNumber(feature, current string) (int, bool) {
	rest, ok := strings.CutPrefix(current, feature+"-")
	if !ok || !sliceSuffix.MatchString("-"+rest) {
		return 0, false
	}
	num, _, _ := strings.Cut(rest, "-")
	n, err := strconv.Atoi(num)
	return n, err == nil
}

// EnsureExcluded adds .bushi/ to the repository's info/exclude unless git already ignores it.
// It runs as a Bushi process, outside Claude Code's protected-path check on .git.
func EnsureExcluded(repo string) error {
	err := exec.Command("git", "-C", repo, "check-ignore", "-q", ".bushi/").Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &exit) || exit.ExitCode() != 1:
		return nil
	}
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--git-path", "info/exclude").Output()
	if err != nil {
		return fmt.Errorf("locating info/exclude: %w", err)
	}
	path := strings.TrimSpace(string(out))
	if !filepath.IsAbs(path) {
		path = filepath.Join(repo, path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(old) > 0 && !strings.HasSuffix(string(old), "\n") {
		old = append(old, '\n')
	}
	_, err = atomicfile.Write(path, append(old, ".bushi/\n"...), 0o644)
	return err
}
