package trial

import (
	"fmt"
	"io"
	"text/tabwriter"
)

// Metric is one transcript-wide number; a Rate is a share of commits or compactions, compared in
// percentage points.
type Metric struct {
	Name  string
	Value float64
	Rate  bool
}

// Metrics sums a transcript's sessions into the numbers compare prints.
func Metrics(sessions []Session) []Metric {
	var commits, cc, in, ms, high, verifiers, stops, open, blocks, staged, fired, saves, compactions, edited, read, named, matched, checkpoints, honoured, contamination int
	for _, s := range sessions {
		for _, c := range s.Commits {
			cc += b2i(c.Conventional)
			in += b2i(c.Inspected)
			ms += b2i(c.Measured)
			high += b2i(len(c.Risk) > 0)
		}
		commits += len(s.Commits)
		verifiers += s.Verifiers
		stops += s.Stops
		open += s.Open
		for _, b := range s.Blocks {
			if b.Hook == StagedFirstBlock {
				staged++
			} else {
				blocks++
			}
		}
		fired += firings(s)
		for _, n := range s.Memory {
			saves += n
		}
		compactions += s.Compactions
		edited += s.Edited
		read += s.Read
		named += s.Named
		matched += s.Matched
		checkpoints += s.Checkpoints
		honoured += s.Honoured
		contamination += len(s.Contamination)
	}
	return []Metric{
		{"commits", float64(commits), false},
		{"conventional subject", rate(cc, commits), true},
		{"staged diff inspected before", rate(in, commits), true},
		{"size measured before", rate(ms, commits), true},
		{"high-risk commits", float64(high), false},
		{"bushi-verifier launches", float64(verifiers), false},
		{"stops", float64(stops), false},
		{"stops with open tasks", float64(open), false},
		{"hook blocks", float64(blocks), false},
		{"commits denied for staging", float64(staged), false},
		{"blocking hook firings", float64(fired), false},
		{"mem_save calls", float64(saves), false},
		{"compactions", float64(compactions), false},
		{"task document read after compaction", rate(read, edited), true},
		{"next task matched after compaction", rate(matched, named), true},
		{"checkpoints honoured", rate(honoured, checkpoints), true},
		{"contamination", float64(contamination), false},
	}
}

// rate is the share in percent, or -1 when there is nothing to share.
func rate(n, of int) float64 {
	if of == 0 {
		return -1
	}
	return 100 * float64(n) / float64(of)
}

// Compare prints each metric of a and b and the change from a to b.
func Compare(w io.Writer, a, b []Metric) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "metric\ta\tb\tdelta")
	for i := range a {
		x, y := a[i], b[i]
		delta := "n/a"
		if x.Value >= 0 && y.Value >= 0 {
			delta = fmt.Sprintf("%+.0f", y.Value-x.Value)
			if x.Rate {
				delta += " pts"
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", x.Name, show(x), show(y), delta)
	}
	tw.Flush()
}

func show(m Metric) string {
	switch {
	case m.Value < 0:
		return "n/a"
	case m.Rate:
		return fmt.Sprintf("%.0f%%", m.Value)
	}
	return fmt.Sprintf("%.0f", m.Value)
}
