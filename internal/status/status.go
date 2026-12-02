// Package status derives a task document's progress from its task lines, slices and git, since the
// document stores no status of its own.
package status

import (
	"fmt"
	"io"
	"strconv"
	"strings"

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
	fmt.Fprintf(w, "tasks: %d of %d done", done, len(tasks))
	if next, ok := taskdoc.NextTask(in.Src); ok {
		fmt.Fprintf(w, "; next: %s %s", next.ID, next.Name)
	}
	fmt.Fprintln(w)
	writeSlice(w, in)
	writeSubstacks(w, in.Src)
	fmt.Fprintf(w, "backup: %s\n", taskdoc.BackupState(in.Repo, in.Path, in.Src))
	writeCheck(w, in.Result)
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

// writeSubstacks prints the slice ranges that land together and, when the task publishes by substack,
// the last one whose tasks, and every earlier one's, are done; an unanswered or invalid key prints
// nothing, since the check line already reports it.
func writeSubstacks(w io.Writer, src []byte) {
	switch v := taskdoc.FrontmatterValue(src, "substacks"); v {
	case "":
	case "none":
		fmt.Fprintln(w, "substacks: one landing")
	default:
		rows := taskdoc.SliceTasks(src)
		cuts, ok := taskdoc.SubstackCuts(v, len(rows))
		if !ok {
			return
		}
		done := map[string]bool{}
		for _, t := range taskdoc.Tasks(src) {
			done[t.ID] = t.Done
		}
		var ranges []string
		ready, landed := "", true
		first := 1
		for _, cut := range append(cuts, len(rows)) {
			r := fmt.Sprintf("%d-%d", first, cut)
			ranges = append(ranges, r)
			for _, ids := range rows[first-1 : cut] {
				for _, id := range ids {
					landed = landed && done[id]
				}
			}
			if landed {
				ready = r
			}
			first = cut + 1
		}
		line := strings.Join(ranges, ", ")
		if ready != "" && taskdoc.Publish(src) == "substack" {
			line += "; ready to deliver: " + ready
		}
		fmt.Fprintf(w, "substacks: %s\n", line)
	}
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
