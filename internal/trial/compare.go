package trial

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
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

// LoadRuns analyzes each run directory in dir that holds transcript.jsonl, returning its sessions and its
// path in dirs, and returns the others as skipped: a run the driver aborted leaves no transcript and is
// rerun, not counted.
func LoadRuns(dir string) (runs [][]Session, dirs, skipped []string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		run := filepath.Join(dir, e.Name())
		path := filepath.Join(run, "transcript.jsonl")
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			skipped = append(skipped, run)
			continue
		}
		sessions, err := Analyze(path)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", run, err)
		}
		runs = append(runs, sessions)
		dirs = append(dirs, run)
	}
	return runs, dirs, skipped, nil
}

// RunTotals sums one run's sessions into the numbers CompareRuns compares across runs. Its explorer rows
// count bushi-explorer launches: counts and tokens are summed, shares pooled over all launches' requests and
// reads, and the peak is the largest launch's.
func RunTotals(sessions []Session) []Metric {
	var all, sub Spend
	var activeMs int64
	var commits, blocks int
	var launches, requests, multi, ranged, reads, peak, handoff, breadth, resumes, partials, reRead int
	for _, s := range sessions {
		for _, l := range s.Explorers {
			launches++
			requests += l.Requests
			multi += l.MultiCall
			ranged += l.RangedReads
			reads += l.RangedReads + l.WholeReads + l.OtherReads
			peak = max(peak, l.PeakContext)
			handoff += l.HandoffTokens
			breadth += b2i(l.Breadth)
			resumes += l.Resumes
			partials += l.Partials
		}
		reRead += s.ReReadTokens
		all.add(s.Spend)
		all.add(s.SubagentSpend)
		sub.add(s.SubagentSpend)
		activeMs += s.ActiveMs
		commits += len(s.Commits)
		for _, b := range s.Blocks {
			if b.Hook != StagedFirstBlock {
				blocks++
			}
		}
	}
	totals := []Metric{
		{"API calls", float64(all.Calls), false},
		{"input tokens", float64(all.Input), false},
		{"cache write tokens", float64(all.CacheWrite), false},
		{"cache read tokens", float64(all.CacheRead), false},
		{"output tokens", float64(all.Output), false},
		{"subagent API calls", float64(sub.Calls), false},
		{"active minutes", float64(activeMs) / 60000, false},
		{"commits", float64(commits), false},
		{"hook blocks", float64(blocks), false},
		{"explorer launches", float64(launches), false},
	}
	mechanisms := []Metric{
		{"explorer requests", float64(requests), false},
		{"explorer multi-call share (%)", rate(multi, requests), true},
		{"explorer ranged-read share (%)", rate(ranged, reads), true},
		{"explorer peak context", float64(peak), false},
		{"explorer handoff tokens", float64(handoff), false},
		{"explorer breadth-word launches", float64(breadth), false},
		{"explorer resumes", float64(resumes), false},
		{"explorer partial handoffs", float64(partials), false},
		{"parent re-read tokens", float64(reRead), false},
	}
	if launches == 0 {
		// Without a launch there is no mechanism to measure, so CompareRuns leaves the run out of these rows.
		for i := range mechanisms {
			mechanisms[i].Value = -1
		}
	}
	return append(totals, mechanisms...)
}

// CompareRuns prints, per metric of RunTotals over the runs of a and b, each side's median and
// interquartile range, the ratio of medians b/a with its bootstrap 95% interval, and the
// Mann-Whitney p-value. Both sides need at least one run. A negative value is one the run lacks and is left
// out of its metric; a side left with none prints n/a.
func CompareRuns(w io.Writer, a, b [][]Metric) {
	fmt.Fprintf(w, "runs: a %d, b %d\n", len(a), len(b))
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "metric\ta median\ta IQR\tb median\tb IQR\tb/a\t95% interval\tp")
	for i, m := range a[0] {
		xs, ys := column(a, i), column(b, i)
		if len(xs) == 0 || len(ys) == 0 {
			side := func(vs []float64) string {
				if len(vs) == 0 {
					return "n/a\tn/a"
				}
				q1, m, q3 := Quartiles(vs)
				return number(m) + "\t" + number(q3-q1)
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\tn/a\tn/a\tn/a\n", m.Name, side(xs), side(ys))
			continue
		}
		q1a, ma, q3a := Quartiles(xs)
		q1b, mb, q3b := Quartiles(ys)
		ratio, interval := "n/a", "n/a"
		if ma != 0 {
			lo, hi := RatioInterval(xs, ys)
			ratio, interval = fmt.Sprintf("%.2f", mb/ma), fmt.Sprintf("[%.2f, %.2f]", lo, hi)
		}
		format := number
		if m.Name == costMetric || m.Name == explorerCostMetric {
			format = cents
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%.3f\n", m.Name, format(ma), format(q3a-q1a), format(mb), format(q3b-q1b), ratio, interval, MannWhitney(xs, ys))
	}
	tw.Flush()
}

func column(runs [][]Metric, i int) []float64 {
	var xs []float64
	for _, ms := range runs {
		if ms[i].Value >= 0 {
			xs = append(xs, ms[i].Value)
		}
	}
	return xs
}

// number rounds to one decimal and never uses exponent notation, which token counts in the millions
// would otherwise get from %g.
func number(x float64) string {
	return strconv.FormatFloat(math.Round(x*10)/10, 'f', -1, 64)
}

// cents shows a run's cost to the cent: runs cost about a dollar, so one decimal would hide their spread.
func cents(x float64) string {
	return strconv.FormatFloat(x, 'f', 2, 64)
}
