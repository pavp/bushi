package threads

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/taskdoc"
)

var (
	rowLine  = regexp.MustCompile(`^\s+- (\d+) (\S+) (\S+)(?: \S+)?$`)
	taskID   = regexp.MustCompile(`^- \[.\] (T[1-9]\d*) `)
	dropKeys = []string{"substacks:", "publish:"}
)

// WorkerDocument returns thread k's own task document from the coordinator's document src: substack k's
// slice rows under their plan numbers, the first starting at start, only the tasks those rows name,
// thread: k, and no substacks or publish line, since a thread publishes nothing. Specs, scope and Log
// stay as they are, so the thread reads the requirements verbatim.
func WorkerDocument(src []byte, k int, start string) ([]byte, []taskdoc.SliceRow, error) {
	if taskdoc.FrontmatterValue(src, "thread") != "" {
		return nil, nil, fmt.Errorf("a thread cannot start threads of its own")
	}
	all := taskdoc.SliceRows(src)
	lo, hi, err := substack(taskdoc.FrontmatterValue(src, "substacks"), len(all), k)
	if err != nil {
		return nil, nil, err
	}
	var rows []taskdoc.SliceRow
	keep := map[string]bool{}
	var out []string
	front, inSlices := 0, false
	for _, l := range strings.Split(string(src), "\n") {
		if front < 2 {
			if strings.TrimSpace(l) == "---" {
				front++
			}
			if m := rowLine.FindStringSubmatch(l); m != nil && inSlices {
				n, _ := strconv.Atoi(m[1])
				if n < lo || n > hi {
					continue
				}
				for _, t := range strings.Split(m[3], ",") {
					keep[t] = true
				}
				row := taskdoc.SliceRow{Number: n, Name: m[2]}
				if n == lo {
					row.Start = start
					l = fmt.Sprintf("  - %d %s %s %s", n, m[2], m[3], start)
				}
				rows = append(rows, row)
				out = append(out, l)
				continue
			}
			inSlices = strings.HasPrefix(l, "slices:")
			if inSlices {
				out = append(out, "thread: "+strconv.Itoa(k))
			}
			if slices.ContainsFunc(dropKeys, func(p string) bool { return strings.HasPrefix(l, p) }) {
				continue
			}
		} else if m := taskID.FindStringSubmatch(l); m != nil && !keep[m[1]] {
			continue
		}
		out = append(out, l)
	}
	doc := []byte(strings.Join(out, "\n"))
	if r := taskdoc.Check(taskdoc.FrontmatterValue(src, "task"), doc); len(r.Errors) > 0 {
		return nil, nil, fmt.Errorf("thread %d's document does not validate: %s", k, r.Errors[0])
	}
	return doc, rows, nil
}

// substack returns the first and last slice numbers of substack k, 1-based; a plan without cuts is one.
func substack(cutsVal string, n, k int) (lo, hi int, err error) {
	var cuts []int
	if cutsVal != "" {
		var ok bool
		if cuts, ok = taskdoc.SubstackCuts(cutsVal, n); !ok {
			return 0, 0, fmt.Errorf("substacks: %s does not cut %d slices", cutsVal, n)
		}
	}
	bounds := append(append([]int{0}, cuts...), n)
	if k < 1 || k >= len(bounds) {
		return 0, 0, fmt.Errorf("the plan has %d substacks; there is no thread %d", len(bounds)-1, k)
	}
	return bounds[k-1] + 1, bounds[k], nil
}
