package taskdoc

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
