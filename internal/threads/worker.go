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
	rowLine    = regexp.MustCompile(`^\s+- (\d+) (\S+) (\S+)(?: \S+)?$`)
	surfaceRow = regexp.MustCompile(`^- (\d+) `)
	taskID     = regexp.MustCompile(`^- \[.\] (T[1-9]\d*) `)
	dropKeys   = []string{"substacks:", "publish:", "threads:"}
)

// WorkerDocument returns thread k's own task document from the coordinator's document src: the slice rows of
// the k-th set of threads: under their plan numbers, the first starting at start, only the tasks those rows name,
// thread: k, only the after entries and ## Slices lines of its own slices, and no substacks, publish or threads line,
// since a thread publishes nothing and starts no thread. Specs, scope and Log
// stay as they are, so the thread reads the requirements verbatim.
func WorkerDocument(src []byte, k int, start string) ([]byte, []taskdoc.SliceRow, error) {
	if taskdoc.FrontmatterValue(src, "thread") != "" {
		return nil, nil, fmt.Errorf("a thread cannot start threads of its own")
	}
	set, err := threadSet(src, k)
	if err != nil {
		return nil, nil, err
	}
	var rows []taskdoc.SliceRow
	keep := map[string]bool{}
	var out []string
	front, inSlices, section, fenced := 0, false, "", false
	for _, l := range strings.Split(string(src), "\n") {
		if front < 2 {
			if strings.TrimSpace(l) == "---" {
				front++
			}
			if m := rowLine.FindStringSubmatch(l); m != nil && inSlices {
				n, _ := strconv.Atoi(m[1])
				if !slices.Contains(set, n) {
					continue
				}
				for _, t := range strings.Split(m[3], ",") {
					keep[t] = true
				}
				row := taskdoc.SliceRow{Number: n, Name: m[2]}
				if n == set[0] {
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
			if v, ok := strings.CutPrefix(l, "after: "); ok {
				if l = ownAfter(v, set); l == "" {
					continue
				}
			}
			if slices.ContainsFunc(dropKeys, func(p string) bool { return strings.HasPrefix(l, p) }) {
				continue
			}
		} else if fence := strings.HasPrefix(l, "```"); fence || fenced {
			// As in taskdoc's checkBody, a fenced line is never a heading or a task.
			fenced = fenced != fence
			if section == "Slices" {
				continue
			}
			// The task readers that decide a thread's next task and readiness read fenced lines too.
			if m := taskID.FindStringSubmatch(l); m != nil && !keep[m[1]] {
				continue
			}
		} else if m := taskID.FindStringSubmatch(l); m != nil && !keep[m[1]] {
			continue
		} else if h, ok := strings.CutPrefix(l, "## "); ok {
			section = strings.TrimSpace(h)
		} else if section == "Slices" && strings.TrimSpace(l) != "" {
			// Only its own slices' lines, as written: the thread's approval compares them with the plan's.
			m := surfaceRow.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			if n, _ := strconv.Atoi(m[1]); !slices.Contains(set, n) {
				continue
			}
		}
		out = append(out, l)
	}
	doc := []byte(strings.Join(out, "\n"))
	if r := taskdoc.Check(taskdoc.FrontmatterValue(src, "task"), doc); len(r.Errors) > 0 {
		return nil, nil, fmt.Errorf("thread %d's document does not validate: %s", k, r.Errors[0])
	}
	return doc, rows, nil
}

// ownAfter returns the after line holding only the entries of the slices in set, or "" when none is left.
func ownAfter(val string, set []int) string {
	var kept []string
	for _, e := range strings.Fields(val) {
		slice, _, _ := strings.Cut(e, ":")
		if n, err := strconv.Atoi(slice); err == nil && slices.Contains(set, n) {
			kept = append(kept, e)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	return "after: " + strings.Join(kept, " ")
}

// threadSet returns the k-th set of the plan's threads: line, 1-based.
func threadSet(src []byte, k int) ([]int, error) {
	val := taskdoc.FrontmatterValue(src, "threads")
	if val == "" {
		return nil, fmt.Errorf("the plan has no threads: line; write the sets of slices that may run as threads (for example threads: 1,2 3) and have the plan approved again")
	}
	sets, err := taskdoc.ThreadSets(val, len(taskdoc.SliceRows(src)))
	if err != nil {
		return nil, fmt.Errorf("threads: %s does not validate (%v); fix it with bushi task check", val, err)
	}
	if k < 1 || k > len(sets) {
		return nil, fmt.Errorf("the plan has %d thread sets; there is no thread %d", len(sets), k)
	}
	return sets[k-1], nil
}
