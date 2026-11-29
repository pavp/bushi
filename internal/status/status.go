// Package status derives a task document's progress from its task lines, slices and git, since the
// document stores no status of its own.
package status

import (
	"fmt"
	"io"
	"strconv"

	"github.com/pavp/bushi/internal/size"
	"github.com/pavp/bushi/internal/taskdoc"
)

type Input struct {
	Repo, Path, Branch string
	Src                []byte
	Result             taskdoc.Result
}

func Write(w io.Writer, in Input) {
	fmt.Fprintf(w, "%s (branch %s)\n", in.Path, in.Branch)
	tasks := taskdoc.Tasks(in.Src)
	done := 0
	for _, t := range tasks {
		if t.Done {
			done++
		}
	}
	next := nextTask(tasks, taskdoc.SliceTaskOrder(in.Src))
	fmt.Fprintf(w, "tasks: %d of %d done", done, len(tasks))
	if next != "" {
		fmt.Fprintf(w, "; next: %s", next)
	}
	fmt.Fprintln(w)
	writeSlice(w, in)
	fmt.Fprintf(w, "backup: %s\n", taskdoc.BackupState(in.Repo, in.Path, in.Src))
	writeCheck(w, in.Result)
}

// nextTask is the first undone task in slice order, since a chain can deliver tasks out of document
// order; tasks no slice lists follow in document order.
func nextTask(tasks []taskdoc.Task, order []string) string {
	for _, id := range append(order, "") {
		for _, t := range tasks {
			if !t.Done && (t.ID == id || id == "") {
				return t.ID + " " + t.Name
			}
		}
	}
	return ""
}

func writeSlice(w io.Writer, in Input) {
	row, ok := size.Current(in.Repo, in.Src, in.Branch)
	if !ok {
		fmt.Fprintln(w, "slice: none started")
		return
	}
	lines, err := size.Measure(in.Repo, row.Start)
	if err != nil {
		fmt.Fprintf(w, "slice: %d %s since %s: cannot measure: %v\n", row.Number, row.Name, row.Start, err)
		return
	}
	budget := taskdoc.FrontmatterValue(in.Src, "budget")
	if _, err := strconv.Atoi(budget); err != nil {
		fmt.Fprintf(w, "slice: %d %s since %s: %d committed changed lines (budget: %s)\n", row.Number, row.Name, row.Start, lines, budget)
		return
	}
	fmt.Fprintf(w, "slice: %d %s since %s: %d of %s committed changed lines\n", row.Number, row.Name, row.Start, lines, budget)
}

func writeCheck(w io.Writer, r taskdoc.Result) {
	switch {
	case len(r.Errors) > 0:
		fmt.Fprintf(w, "check: %d %s (run bushi task check)\n", len(r.Errors), plural(len(r.Errors), "error"))
	case len(r.Warnings) > 0:
		fmt.Fprintf(w, "check: ok, %d %s (run bushi task check)\n", len(r.Warnings), plural(len(r.Warnings), "warning"))
	default:
		fmt.Fprintln(w, "check: ok")
	}
}

func plural(n int, noun string) string {
	if n == 1 {
		return noun
	}
	return noun + "s"
}
