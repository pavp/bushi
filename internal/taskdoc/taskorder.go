package taskdoc

import "strings"

// TaskSlice returns the first slices row that lists the task, since a task can span several slices.
func TaskSlice(src []byte, id string) (SliceRow, bool) {
	rows := SliceRows(src)
	for i, ids := range SliceTasks(src) {
		for _, t := range ids {
			if t == id && i < len(rows) {
				return rows[i], true
			}
		}
	}
	return SliceRow{}, false
}

// checkSliceCoverage warns once, on the slices line, when slices rows exist and a task no row lists is
// still planned: a task added to an approved plan without its row reads as in no slice, and a row fixed
// later costs a second approval.
func checkSliceCoverage(r *Result, src []byte, frontmatter []string, tasks []bodyLine) {
	if len(SliceRows(src)) == 0 {
		return
	}
	listed := map[string]bool{}
	for _, ids := range SliceTasks(src) {
		for _, id := range ids {
			listed[id] = true
		}
	}
	var missing []string
	for _, l := range tasks {
		m := taskFields(l.text)
		if m == nil || l.fenced || m[1] == "-" || listed[m[2]] {
			continue
		}
		missing = append(missing, m[2])
	}
	if len(missing) == 0 {
		return
	}
	subject := strings.Join(missing, ", ") + " are"
	if len(missing) == 1 {
		subject = missing[0] + " is"
	}
	for i, l := range frontmatter {
		if m := keyLine.FindStringSubmatch(l); m != nil && m[1] == "slices" {
			r.warnf(i+2, "%s in no slices row; add each ID to the row of the slice that builds it, in the same write as its task line, since a later row change needs a new approval", subject)
			return
		}
	}
}

// checkSliceOrder warns when a task line sits below one whose first slice comes later, so ## Tasks reads in
// the order the slices are built; tasks no slice lists are left where they are.
func checkSliceOrder(r *Result, src []byte, tasks []bodyLine) {
	prevID, prevSlice := "", 0
	for _, l := range tasks {
		m := taskFields(l.text)
		if m == nil || l.fenced {
			continue
		}
		row, ok := TaskSlice(src, m[2])
		if !ok {
			continue
		}
		if row.Number < prevSlice {
			r.warnf(l.n, "%s is in slice %d but follows %s of slice %d; list ## Tasks in slice order: move %s's line up to its slice, keeping its ID (never renumber)", m[2], row.Number, prevID, prevSlice, m[2])
			continue
		}
		prevID, prevSlice = m[2], row.Number
	}
}
