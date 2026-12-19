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
	// Base is the ref whose test:source ratio the status prints; empty prints no ratio line.
	Base string
}

func Write(w io.Writer, in Input) {
	fmt.Fprintf(w, "%s (branch %s)\n", in.Path, in.Branch)
	tasks := taskdoc.Tasks(in.Src)
	done, dropped := 0, 0
	for _, t := range tasks {
		switch {
		case t.Dropped:
			dropped++
		case t.Done:
			done++
		}
	}
	fmt.Fprintf(w, "tasks: %d of %d done", done, len(tasks))
	if dropped > 0 {
		fmt.Fprintf(w, ", %d dropped", dropped)
	}
	if next, ok := taskdoc.NextTask(in.Src); ok {
		fmt.Fprintf(w, "; next: %s %s", next.ID, next.Name)
		if row, ok := taskdoc.TaskSlice(in.Src, next.ID); ok {
			fmt.Fprintf(w, " (slice %d %s)", row.Number, row.Name)
		}
	}
	fmt.Fprintln(w)
	writeSlice(w, in)
	if in.Base != "" {
		// A base that cannot be read has no measured ratio.
		ratio, _ := size.TestRatio(in.Repo, in.Base)
		fmt.Fprintln(w, ratio.Line(in.Base))
	}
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
	budget := taskdoc.SliceBudget(in.Src, row)
	if _, err := strconv.Atoi(budget); err != nil {
		kind := "budget"
		if row.Budget != "" {
			kind = "slice budget"
		}
		fmt.Fprintf(w, "slice: %d %s since %s: %d committed changed lines (%s: %s)\n", row.Number, row.Name, row.Start, lines, kind, budget)
		return
	}
	own := ""
	if row.Budget != "" {
		own = " (slice budget)"
	}
	fmt.Fprintf(w, "slice: %d %s since %s: %d of %s committed changed lines%s\n", row.Number, row.Name, row.Start, lines, budget, own)
}

// writeSubstacks prints the slice ranges that land together and, when the task publishes by substack,
// the last one whose tasks, and every earlier one's, are done; an unanswered or invalid key prints
// nothing, since the check line already reports it.
func writeSubstacks(w io.Writer, src []byte) {
	switch taskdoc.FrontmatterValue(src, "substacks") {
	case "":
	case "none":
		fmt.Fprintln(w, "substacks: one landing")
	default:
		subs, ok := taskdoc.Substacks(src)
		if !ok {
			return
		}
		ranges := make([]string, len(subs))
		for i, s := range subs {
			ranges[i] = s.String()
		}
		line := strings.Join(ranges, ", ")
		if ready, ok := taskdoc.ReadySubstack(src); ok {
			line += "; ready to deliver: " + ready.String()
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
