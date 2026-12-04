package threads

import (
	"fmt"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/taskdoc"
)

const (
	// MinThreadLines is the low end of forecast a thread set needs: the low end, since this is a benefit
	// test and the budget gate already takes the high end; its own number, since budget: may be
	// "exception" or set by the user.
	MinThreadLines = 400
	// MaxReady is how many threads of a task may sit ready before one is integrated and cleaned:
	// review is the bottleneck.
	MaxReady = 2
)

// StartRule says whether thread set k (1-based, from threads:) of the plan src may start now, given the
// state files and the cap on working threads; the error says why not and what to do next. Thread k
// holds set k. Every thread not ready counts as working, a failed one included until it is cleaned.
func StartRule(src []byte, k int, states []State, limit int) error {
	task := taskdoc.FrontmatterValue(src, "task")
	rows := taskdoc.SliceRows(src)
	var nums []int
	for _, r := range rows {
		nums = append(nums, r.Number)
	}
	set, err := threadSet(src, k)
	if err != nil {
		return err
	}
	sets, _ := taskdoc.ThreadSets(taskdoc.FrontmatterValue(src, "threads"), len(rows))
	deps, err := taskdoc.AfterDeps(taskdoc.FrontmatterValue(src, "after"), nums, false)
	if err != nil {
		return fmt.Errorf("after: entry %v does not validate; fix it with bushi task check", err)
	}
	done := doneSlices(src)
	surf := taskdoc.SliceSurfaces(src)

	if s, p, ok := migration(surf, set); ok {
		return fmt.Errorf("set %d touches the migration path %s; a set touching migrations runs in sequence, so leave slice %d out of threads: and have the plan approved again", k, p, s)
	}
	for _, s := range set {
		for _, d := range deps[s] {
			if !slices.Contains(set, d) && !done[d] {
				return fmt.Errorf("slice %d needs slice %d, which is not done; finish slice %d, then start thread %d again", s, d, d, k)
			}
		}
	}
	for _, s := range set {
		if _, ok := surf[s]; !ok {
			return fmt.Errorf("slice %d has no ## Slices line, so its files and forecast are unknown; add it and have the plan approved again", s)
		}
	}

	var working, ready []State
	for _, st := range states {
		if st.Task != task || st.Thread == k {
			continue
		}
		if st.State == Ready {
			ready = append(ready, st)
		} else {
			working = append(working, st)
		}
	}
	if len(working) >= limit {
		return fmt.Errorf("%d threads of task %s are working and the cap is %d; wait for one to be ready (bushi thread wait), then start thread %d again", len(working), task, limit, k)
	}
	if len(ready) >= MaxReady {
		return fmt.Errorf("%d threads of task %s are ready and not yet cleaned; integrate them and run bushi thread clean, then start thread %d again", len(ready), task, k)
	}
	inSets := map[int]bool{}
	for _, s := range sets {
		for _, n := range s {
			inSets[n] = true
		}
	}
	var coordinator []int
	for _, n := range nums {
		if !inSets[n] && !done[n] {
			coordinator = append(coordinator, n)
		}
	}
	for _, c := range coordinator {
		if _, ok := surf[c]; !ok {
			return fmt.Errorf("slice %d, which the coordinator does outside every thread set, has no ## Slices line, so its files cannot be shown apart from set %d's; add its ## Slices line and have the plan approved again", c, k)
		}
	}
	for _, st := range working {
		if a, b, ok := overlap(surf, set, st.Slices); ok {
			return fmt.Errorf("slice %d's files %s overlap slice %d's %s, which thread %d is working on; wait for thread %d to be ready, then start thread %d again", a, b.mine, b.slice, b.theirs, st.Thread, st.Thread, k)
		}
	}
	if a, b, ok := overlap(surf, set, coordinator); ok {
		return fmt.Errorf("slice %d's files %s overlap slice %d's %s, which the coordinator does outside every thread set; finish slice %d first, or move the slices apart and have the plan approved again", a, b.mine, b.slice, b.theirs, b.slice)
	}

	if low := lowEnd(surf, set); low < MinThreadLines {
		return fmt.Errorf("set %d forecasts at least %d lines, under the %d a thread pays off at; run its slices in sequence", k, low, MinThreadLines)
	}
	if !runsBeside(k, sets, deps, done, surf, working, coordinator, states, task, limit) {
		return fmt.Errorf("nothing else would run beside set %d (no other startable set, working thread or %d lines of independent coordinator slices); one thread while the coordinator waits is slower than sequence, so run its slices in sequence", k, MinThreadLines)
	}
	return nil
}

// runsBeside says whether something else runs while set k does: a working thread, another set that
// could start now beside it under the cap, or coordinator slices outside every set, independent of set
// k, reaching MinThreadLines.
func runsBeside(k int, sets [][]int, deps map[int][]int, done map[int]bool, surf map[int]taskdoc.Surface, working []State, coordinator []int, states []State, task string, limit int) bool {
	if len(working) > 0 {
		return true
	}
	started := map[int]bool{}
	for _, st := range states {
		if st.Task == task {
			started[st.Thread] = true
		}
	}
	for j, other := range sets {
		if j+1 == k || started[j+1] || limit < 2 {
			continue
		}
		_, _, clashes := overlap(surf, sets[k-1], other)
		_, _, holds := overlap(surf, other, coordinator)
		_, _, migrates := migration(surf, other)
		ok := !clashes && !holds && !migrates
		for _, s := range other {
			if _, has := surf[s]; !has {
				ok = false
			}
			for _, d := range deps[s] {
				if !slices.Contains(other, d) && !done[d] {
					ok = false
				}
			}
		}
		if ok && lowEnd(surf, other) >= MinThreadLines {
			return true
		}
	}
	var free []int
	for _, c := range coordinator {
		if !slices.ContainsFunc(sets[k-1], func(s int) bool { return reaches(deps, c, s) || reaches(deps, s, c) }) {
			free = append(free, c)
		}
	}
	return lowEnd(surf, free) >= MinThreadLines
}

// migration names the first slice of set and its path that risk.Classify takes for a migration.
func migration(surf map[int]taskdoc.Surface, set []int) (int, string, bool) {
	for _, s := range set {
		for _, p := range surf[s].Paths {
			// A bare path may be a directory, so it is classified as one too.
			if f := risk.Classify([]string{p, p + "/x"}); slices.ContainsFunc(f, func(f risk.Finding) bool { return f.Class == "migration" }) {
				return s, p, true
			}
		}
	}
	return 0, "", false
}

// reaches says whether slice a needs slice b, directly or through other slices.
func reaches(deps map[int][]int, a, b int) bool {
	for _, d := range deps[a] {
		if d == b || reaches(deps, d, b) {
			return true
		}
	}
	return false
}

func lowEnd(surf map[int]taskdoc.Surface, set []int) int {
	sum := 0
	for _, s := range set {
		sum += surf[s].Low
	}
	return sum
}

// doneSlices holds the slices whose every task is checked off in the plan.
func doneSlices(src []byte) map[int]bool {
	checked := map[string]bool{}
	for _, t := range taskdoc.Tasks(src) {
		checked[t.ID] = t.Done
	}
	out := map[int]bool{}
	tasks := taskdoc.SliceTasks(src)
	for i, r := range taskdoc.SliceRows(src) {
		out[r.Number] = !slices.ContainsFunc(tasks[i], func(id string) bool { return !checked[id] })
	}
	return out
}

type clash struct {
	slice        int
	mine, theirs string
}

// overlap names the first slice of set whose files may meet those of a slice of others.
func overlap(surf map[int]taskdoc.Surface, set, others []int) (int, clash, bool) {
	for _, s := range set {
		for _, o := range others {
			for _, a := range surf[s].Paths {
				for _, b := range surf[o].Paths {
					if overlaps(a, b) {
						return s, clash{o, a, b}, true
					}
				}
			}
		}
	}
	return 0, clash{}, false
}

// overlaps says whether two repo-relative paths or globs may name a common file. It errs toward yes:
// each side is cut at its first wildcard, and the two may meet when one fixed part runs into the other.
// A bare path may be a directory, so it meets everything under it.
func overlaps(a, b string) bool {
	pa, ga := fixed(a)
	pb, gb := fixed(b)
	switch {
	case !ga && !gb:
		return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
	case !ga:
		return strings.HasPrefix(a, pb) || strings.HasPrefix(pb, a+"/")
	case !gb:
		return strings.HasPrefix(b, pa) || strings.HasPrefix(pa, b+"/")
	}
	return strings.HasPrefix(pa, pb) || strings.HasPrefix(pb, pa)
}

// fixed returns p up to its first wildcard and whether it has one.
func fixed(p string) (string, bool) {
	if i := strings.IndexAny(p, "*?["); i >= 0 {
		return p[:i], true
	}
	return p, false
}
