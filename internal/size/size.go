// Package size measures the current slice of a task document against its budget, reporting each
// overrun once per slice start and budget.
package size

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/taskdoc"
)

// lockfiles are the lockfiles bushi-slice-diff names; TestLockfilesMatchTheSlicingSkill keeps them in step.
var lockfiles = []string{
	"pnpm-lock.yaml", "package-lock.json", "yarn.lock", "Cargo.lock", "go.sum", "poetry.lock", "uv.lock", "Pipfile.lock", "Gemfile.lock", "composer.lock", "pubspec.lock", "Package.resolved", "Podfile.lock", "mix.lock", "flake.lock", "bun.lock", "packages.lock.json", "gradle.lockfile",
}

type Report struct {
	Slice     int // the row's number, 0 when the document has no started slice row
	Name      string
	Start     string
	Lines     int
	Tests     int // of Lines, the changed test lines
	Budget    int // 0 under budget=exception
	Exception bool
	Forecast  string // the row's own <low>-<high>, empty when it has none
	Landed    bool   // a commit landed on the branch since the last observation
	New       bool   // over the budget or Outside, and not reported yet for this slice start and budget
	Outside   bool   // the start is not in HEAD's history, so nothing was measured
}

// Lines is the changed lines of a measurement: the total, how many of them are tests, and how many
// are documentation that is not a test.
type Lines struct {
	Total, Tests, Docs int
}

func (l Lines) add(o Lines) Lines {
	return Lines{l.Total + o.Total, l.Tests + o.Tests, l.Docs + o.Docs}
}

// Start returns the commit the current slice starts at: the slice branch's own row, else where it
// forked from the previous slice branch (the feature branch for slice 1), else the last started
// row, else base-commit.
func Start(repo string, doc []byte, branch string) string { return startRow(repo, doc, branch).Start }

// startRow is the current slice's row; while no row has a start it is the first row measured from
// base-commit on the task's own branch and on slice 1's, and a row holding only base-commit on any
// other branch or when the document has no rows.
func startRow(repo string, doc []byte, branch string) taskdoc.SliceRow {
	if r, ok := Current(repo, doc, branch); ok {
		return r
	}
	var r taskdoc.SliceRow
	feature := taskdoc.FrontmatterValue(doc, "branch")
	n, onSlice := taskdoc.SliceNumber(feature, branch)
	if rows := taskdoc.SliceRows(doc); len(rows) > 0 && (branch == feature || onSlice && n == 1) {
		r = rows[0]
	}
	r.Start = taskdoc.FrontmatterValue(doc, "base-commit")
	return r
}

// Current returns the slice branch's own started row, else that row starting where the branch forked
// from the previous slice branch, else the last started row.
func Current(repo string, doc []byte, branch string) (taskdoc.SliceRow, bool) {
	rows := taskdoc.SliceRows(doc)
	feature := taskdoc.FrontmatterValue(doc, "branch")
	if n, ok := taskdoc.SliceNumber(feature, branch); ok {
		prev := ""
		if n == 1 {
			prev = feature
		}
		for _, r := range rows {
			if r.Number == n-1 {
				prev = fmt.Sprintf("%s-%d-%s", feature, r.Number, r.Name)
			}
		}
		for _, r := range rows {
			if r.Number != n {
				continue
			}
			if r.Start != "" {
				return r, true
			}
			if start, ok := forkPoint(repo, prev); ok {
				r.Start = start
				return r, true
			}
		}
	}
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].Start != "" {
			return rows[i], true
		}
	}
	return taskdoc.SliceRow{}, false
}

// Measure is the total of MeasureLines, or errOutside.
func Measure(repo, start string) (int, error) {
	if !holds(repo, start) {
		return 0, errOutside
	}
	l, err := MeasureLines(repo, start)
	return l.Total, err
}

// MeasureLines sums additions and deletions from start to HEAD, skipping binaries, lockfiles,
// snapshots, linguist-generated paths and .bushi/, as the slicing skills count, and counts the
// test lines among them apart (see IsTest), and apart again the other lines of linguist-documentation
// paths, which stay in the total since the budget counts what a reviewer reads.
func MeasureLines(repo, start string) (Lines, error) {
	return measure(repo, start+"..HEAD")
}

// Slice is the total of SliceLines.
func Slice(repo string, doc []byte, branch string, next *Next) (taskdoc.SliceRow, int, error) {
	row, l, err := SliceLines(repo, doc, branch, next)
	return row, l.Total, err
}

// SliceLines returns the current slice's row, its Start where the slice starts, and its changed lines,
// adding what next would commit when it is given. On the tracker of a delivery: chain the slices
// arrive through merges, each measured on its own branch, so its slice is only the work committed on
// it directly since base-commit, under a row holding only that start. A start outside HEAD's history is
// errOutside: a diff from it would count another branch's work.
func SliceLines(repo string, doc []byte, branch string, next *Next) (taskdoc.SliceRow, Lines, error) {
	if taskdoc.FrontmatterValue(doc, "delivery") != "chain" || branch != taskdoc.FrontmatterValue(doc, "branch") {
		row := startRow(repo, doc, branch)
		if row.Start == "" {
			return row, Lines{}, nil
		}
		if !holds(repo, row.Start) {
			return row, Lines{}, errOutside
		}
		if next == nil {
			lines, err := MeasureLines(repo, row.Start)
			return row, lines, err
		}
		lines, err := MeasureNext(repo, row.Start, *next)
		return row, lines, err
	}
	row := taskdoc.SliceRow{Start: taskdoc.FrontmatterValue(doc, "base-commit")}
	if row.Start == "" {
		return row, Lines{}, nil
	}
	if !holds(repo, row.Start) {
		return row, Lines{}, errOutside
	}
	commits, err := git(repo, "rev-list", "--first-parent", "--no-merges", row.Start+"..HEAD")
	if err != nil {
		return row, Lines{}, err
	}
	var total Lines
	for _, c := range strings.Fields(commits) {
		n, err := measure(repo, c+"^!")
		if err != nil {
			return row, Lines{}, err
		}
		total = total.add(n)
	}
	if next != nil {
		n, err := MeasureNext(repo, "HEAD", *next)
		if err != nil {
			return row, Lines{}, err
		}
		total = total.add(n)
	}
	return row, total, nil
}

var errOutside = errors.New("the slice starts outside this branch's history")

// holds reports whether sha is in HEAD's history.
func holds(repo, sha string) bool {
	_, err := git(repo, "merge-base", "--is-ancestor", sha, "HEAD")
	return err == nil
}

// Next is what the next commit takes: the index, the tracked working tree (commit -a), or HEAD with the
// working tree of its pathspecs.
type Next struct {
	Worktree bool
	Paths    []string
}

// MeasureNext counts as MeasureLines does from start to what the next commit would hold.
func MeasureNext(repo, start string, next Next) (Lines, error) {
	switch {
	case len(next.Paths) > 0:
		rest := []string{start, "HEAD", "--"}
		for _, p := range next.Paths {
			rest = append(rest, ":(exclude)"+p)
		}
		kept, err := measure(repo, rest...)
		if err != nil {
			return Lines{}, err
		}
		paths, err := measure(repo, append([]string{start, "--"}, next.Paths...)...)
		return kept.add(paths), err
	case next.Worktree:
		return measure(repo, start)
	}
	return measure(repo, "--cached", start)
}

func measure(repo string, rev ...string) (Lines, error) {
	out, err := git(repo, append([]string{"diff", "--numstat", "-M", "-z"}, rev...)...)
	if err != nil {
		return Lines{}, err
	}
	type row struct {
		path     string
		add, del int
	}
	var rows []row
	tok := strings.Split(out, "\x00")
	for i := 0; i < len(tok); i++ {
		f := strings.SplitN(tok[i], "\t", 3)
		if len(f) != 3 {
			continue
		}
		p := f[2]
		if p == "" && i+2 < len(tok) {
			p = tok[i+2]
			i += 2
		}
		add, errA := strconv.Atoi(f[0])
		del, errD := strconv.Atoi(f[1])
		if errA != nil || errD != nil || skipped(p) {
			continue
		}
		rows = append(rows, row{p, add, del})
	}
	if len(rows) == 0 {
		return Lines{}, nil
	}
	paths := make([]string, len(rows))
	for i, r := range rows {
		paths[i] = r.path
	}
	marked, err := linguistAttrs(repo, paths)
	if err != nil {
		return Lines{}, err
	}
	var total Lines
	for _, r := range rows {
		a := marked[r.path]
		if a.generated {
			continue
		}
		n := r.add + r.del
		total.Total += n
		switch {
		case IsTest(r.path):
			total.Tests += n
		case a.documentation:
			total.Docs += n
		}
	}
	return total, nil
}

func skipped(p string) bool {
	return strings.HasPrefix(p, ".bushi/") || slices.Contains(lockfiles, path.Base(p)) ||
		slices.Contains(strings.Split(path.Dir(p), "/"), "__snapshots__")
}

type linguist struct{ generated, documentation bool }

// linguistAttrs reads which paths .gitattributes marks linguist-generated or linguist-documentation.
func linguistAttrs(repo string, paths []string) (map[string]linguist, error) {
	out, err := git(repo, append([]string{"check-attr", "-z", "linguist-generated", "linguist-documentation", "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	tok := strings.Split(out, "\x00")
	marked := map[string]linguist{}
	for i := 0; i+2 < len(tok); i += 3 {
		if v := tok[i+2]; v != "set" && v != "true" {
			continue
		}
		a := marked[tok[i]]
		switch tok[i+1] {
		case "linguist-generated":
			a.generated = true
		case "linguist-documentation":
			a.documentation = true
		}
		marked[tok[i]] = a
	}
	return marked, nil
}

type warned struct {
	Start  string `json:"start"`
	Budget int    `json:"budget"`
}

type state struct {
	Head   string   `json:"head"`
	Branch string   `json:"branch,omitempty"`
	Warned []warned `json:"warned"`
}

// Observe measures the slice when HEAD moved since the last call, and returns a report when a commit
// landed on the branch since then, or the slice is over a numeric budget not yet reported for the same
// slice start (the first call, which has no previous HEAD, and a checkout report only the latter).
func Observe(repo string, doc []byte, branch string) (Report, bool, error) {
	head, err := git(repo, "rev-parse", "HEAD")
	if err != nil {
		return Report{}, false, err
	}
	gitDir, err := git(repo, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return Report{}, false, err
	}
	file := filepath.Join(gitDir, "bushi", "size.json")
	var st state
	if data, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(data, &st); err != nil {
			st = state{}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Report{}, false, err
	}
	if st.Head == head {
		if st.Branch == branch {
			return Report{}, false, nil
		}
		// A branch created at the tip leaves HEAD unchanged; its first commit must still count as landed.
		st.Branch = branch
		return Report{}, false, save(file, st)
	}
	landed := st.Head != "" && st.Branch == branch && advanced(repo, st.Head, head)
	st.Head, st.Branch = head, branch
	r, ok, err := measureReport(repo, doc, branch, st.Warned)
	if err != nil {
		return Report{}, false, err
	}
	r.Landed = landed
	report := ok && (landed && !r.Outside || r.New)
	if r.New {
		st.Warned = append(st.Warned, warned{r.Start, r.Budget})
	}
	if !report {
		r = Report{}
	}
	return r, report, save(file, st)
}

// advanced reports whether HEAD moved from prev to a descendant through commits that are not merges on
// its first-parent line, the last move being a commit: an amend, rebase, reset or checkout leaves prev
// out of HEAD's history, a merge only brings in work that was measured where it landed, and a forward
// reset or fast-forward merge reaches a descendant without committing. The reflog is the only record of
// that last move that also covers a commit a subagent made; with reflogs off nothing is reported.
func advanced(repo, prev, head string) bool {
	if _, err := git(repo, "merge-base", "--is-ancestor", prev, head); err != nil {
		return false
	}
	move, err := git(repo, "reflog", "-1", "--format=%gs", "HEAD")
	if err != nil || !(strings.HasPrefix(move, "commit") || strings.HasPrefix(move, "cherry-pick") || strings.HasPrefix(move, "revert")) {
		return false
	}
	out, err := git(repo, "rev-list", "--first-parent", "--no-merges", "-1", prev+".."+head)
	return err == nil && out != ""
}

// Ceiling is the most changed lines a slice measured against budget holds before it counts as over: a
// document's default budget tolerates 5% more, rounded up, since a forecast landing a few lines past it
// is not worth a split; a slice row's own budget, or one the user named, is exact.
func Ceiling(doc []byte, row taskdoc.SliceRow, budget int) int {
	if row.Budget != "" || taskdoc.FrontmatterValue(doc, "budget-source") == "user" {
		return budget
	}
	return budget + (budget*5+99)/100
}

// measureReport measures the current slice; it is not ok when the budget is neither a positive number
// nor exception, or no slice has a start.
func measureReport(repo string, doc []byte, branch string, done []warned) (Report, bool, error) {
	row, lines, err := SliceLines(repo, doc, branch, nil)
	b := taskdoc.SliceBudget(doc, row)
	budget, nan := strconv.Atoi(b)
	exception := b == "exception"
	if !exception && (nan != nil || budget < 1) {
		return Report{}, false, nil
	}
	if errors.Is(err, errOutside) {
		return Report{Start: row.Start, Budget: budget, Outside: true, New: !slices.Contains(done, warned{row.Start, budget})}, true, nil
	}
	if err != nil || row.Start == "" {
		return Report{}, false, err
	}
	r := Report{Slice: row.Number, Name: row.Name, Start: row.Start, Lines: lines.Total, Tests: lines.Tests, Budget: budget, Exception: exception, Forecast: row.Forecast}
	r.New = !exception && lines.Total > Ceiling(doc, row, budget) && !slices.Contains(done, warned{row.Start, budget})
	return r, true, nil
}

// forkPoint returns where HEAD left branch, abbreviated, when branch exists locally.
func forkPoint(repo, branch string) (string, bool) {
	if branch == "" {
		return "", false
	}
	base, err := git(repo, "merge-base", "HEAD", "refs/heads/"+branch)
	if err != nil {
		return "", false
	}
	short, err := git(repo, "rev-parse", "--short", base)
	return short, err == nil
}

func save(file string, st state) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	_, err = atomicfile.Write(file, data, 0o644)
	return err
}

func git(repo string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimRight(string(out), "\n"), nil
}
