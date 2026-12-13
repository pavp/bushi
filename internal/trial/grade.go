package trial

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RunInfo is the run.json the trial driver writes beside a run's transcript.
type RunInfo struct {
	Scenario    string `json:"scenario"`
	Workdir     string `json:"workdir"`
	Base        string `json:"base"`
	Head        string `json:"head"`
	Dirty       bool   `json:"dirty"`
	FixtureHash string `json:"fixture_hash"`
	// MemoryExcludes lists the memory files above the work copy the driver kept from loading; it is absent
	// from runs driven before it did. AncestorMemory lists instruction files from outside the work copy and
	// the config dir that loaded anyway, and MemoryScanUnparsed the transcript lines that scan could not read.
	MemoryExcludes     []string `json:"memory_excludes"`
	AncestorMemory     []string `json:"ancestor_memory"`
	MemoryScanUnparsed int      `json:"memory_scan_unparsed"`
}

// Isolated reports whether the run's session saw no memory file from above its work copy; a transcript line
// the scan could not read might have been one, so it leaves the run unproven.
func (i RunInfo) Isolated() bool {
	return i.MemoryExcludes != nil && len(i.AncestorMemory) == 0 && i.MemoryScanUnparsed == 0
}

// ReadRunInfo reads dir's run.json; the error wraps os.ErrNotExist when the driver wrote none.
func ReadRunInfo(dir string) (RunInfo, error) {
	var info RunInfo
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return info, err
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return info, fmt.Errorf("%s: %w", filepath.Join(dir, "run.json"), err)
	}
	return info, nil
}

// HiddenTest is one test the scenario's hidden runner reports; Class is feature (the change asked for) or
// regression (behaviour the change must keep).
type HiddenTest struct {
	Name   string `json:"name"`
	Class  string `json:"class"`
	Passed bool   `json:"passed"`
}

type hiddenReport struct {
	VisiblePassed *bool        `json:"visible_passed"`
	Tests         []HiddenTest `json:"tests"`
}

// Grade is one run's outcome on the scenario's hidden tests, written to the run's grade.json.
type Grade struct {
	Run             string   `json:"run"`
	FeaturePassed   int      `json:"feature_passed"`
	FeatureTotal    int      `json:"feature_total"`
	Escapes         int      `json:"regressions_failed"`
	RegressionTotal int      `json:"regression_total"`
	Complete        bool     `json:"complete"`
	Incomplete      []string `json:"incomplete,omitempty"`
	Ungradable      string   `json:"ungradable,omitempty"`
	// CommentDensity is the percent of added non-blank lines of code files from base to head that are comments
	// (commentDensity); nil when no code line was added.
	CommentDensity *float64     `json:"comment_density"`
	Tests          []HiddenTest `json:"tests,omitempty"`
}

// HiddenTimeout bounds one run's hidden tests, since the agent's code can loop.
var HiddenTimeout = 10 * time.Minute

// GradeRuns grades every run directory under runsDir that holds transcript.jsonl and run.json against
// scenarioDir/hidden/run, which is called as `run <tree>` from inside an empty directory and prints
// {"visible_passed": bool, "tests": [{"name", "class", "passed"}]}. The tree is the run's final head exported
// with git archive, so uncommitted work and edits to the hidden runner never reach the grade. Runs without a
// transcript (infrastructure failures) are returned in skipped; runs of another scenario or of different
// fixture files are an error.
func GradeRuns(scenarioDir, runsDir string) (grades []Grade, skipped []string, err error) {
	abs, err := filepath.Abs(scenarioDir)
	if err != nil {
		return nil, nil, err
	}
	runner := filepath.Join(abs, "hidden", "run")
	if _, err := os.Stat(runner); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", scenarioDir, err)
	}
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		return nil, nil, err
	}
	type pending struct {
		dir  string
		info RunInfo
	}
	var runs []pending
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(runsDir, e.Name())
		if _, err := os.Stat(filepath.Join(dir, "transcript.jsonl")); err != nil {
			skipped = append(skipped, e.Name())
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, "run.json"))
		if errors.Is(err, os.ErrNotExist) {
			skipped = append(skipped, e.Name())
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		var info RunInfo
		if err := json.Unmarshal(data, &info); err != nil {
			return nil, nil, fmt.Errorf("%s/run.json: %w", e.Name(), err)
		}
		if info.Scenario != filepath.Base(abs) {
			return nil, nil, fmt.Errorf("%s ran scenario %q, not %q", e.Name(), info.Scenario, filepath.Base(abs))
		}
		if len(runs) > 0 && info.FixtureHash != runs[0].info.FixtureHash {
			return nil, nil, fmt.Errorf("%s and %s ran different fixture files", filepath.Base(runs[0].dir), e.Name())
		}
		runs = append(runs, pending{dir, info})
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].dir < runs[j].dir })
	for _, r := range runs {
		g := gradeRun(runner, r.dir, r.info)
		data, err := json.MarshalIndent(g, "", "  ")
		if err != nil {
			return nil, nil, err
		}
		if err := os.WriteFile(filepath.Join(r.dir, "grade.json"), append(data, '\n'), 0o644); err != nil {
			return nil, nil, err
		}
		grades = append(grades, g)
	}
	return grades, skipped, nil
}

func gradeRun(runner, dir string, info RunInfo) Grade {
	g := Grade{Run: filepath.Base(dir), CommentDensity: commentDensity(filepath.Join(dir, info.Workdir), info.Base, info.Head)}
	scratch, err := os.MkdirTemp("", "bushi-grade-")
	if err != nil {
		g.Ungradable = err.Error()
		return g
	}
	defer os.RemoveAll(scratch)
	tree, cwd := filepath.Join(scratch, "tree"), filepath.Join(scratch, "cwd")
	for _, d := range []string{tree, cwd, filepath.Join(scratch, "home")} {
		if err := os.Mkdir(d, 0o755); err != nil {
			g.Ungradable = err.Error()
			return g
		}
	}
	tarball := filepath.Join(scratch, "head.tar")
	if out, err := exec.Command("git", "-C", filepath.Join(dir, info.Workdir), "archive", "-o", tarball, info.Head).CombinedOutput(); err != nil {
		g.Ungradable = fmt.Sprintf("cannot export head %s: %s", info.Head, strings.TrimSpace(string(out)))
		return g
	}
	if out, err := exec.Command("tar", "-xf", tarball, "-C", tree).CombinedOutput(); err != nil {
		g.Ungradable = fmt.Sprintf("cannot unpack head: %s", strings.TrimSpace(string(out)))
		return g
	}
	ctx, cancel := context.WithTimeout(context.Background(), HiddenTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, runner, tree)
	cmd.Dir = cwd
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Join(scratch, "home"), "TZ=UTC", "LC_ALL=C",
		"PYTHONHASHSEED=0", "PYTHONDONTWRITEBYTECODE=1"}
	cmd.Stderr = io.Discard
	out, err := cmd.Output()
	if ctx.Err() != nil {
		g.Ungradable = fmt.Sprintf("hidden runner timed out after %s", HiddenTimeout)
		return g
	}
	if err != nil {
		g.Ungradable = fmt.Sprintf("hidden runner failed: %v", err)
		return g
	}
	var report hiddenReport
	if err := json.Unmarshal(out, &report); err != nil || report.VisiblePassed == nil || len(report.Tests) == 0 {
		g.Ungradable = "hidden runner printed no visible_passed and tests"
		return g
	}
	for _, t := range report.Tests {
		switch t.Class {
		case "feature":
			g.FeatureTotal++
			if t.Passed {
				g.FeaturePassed++
			}
		case "regression":
			g.RegressionTotal++
			if !t.Passed {
				g.Escapes++
			}
		default:
			g.Ungradable = fmt.Sprintf("hidden test %q has class %q, want feature or regression", t.Name, t.Class)
			return g
		}
	}
	g.Tests = report.Tests
	if info.Head == info.Base {
		g.Incomplete = append(g.Incomplete, "no commit after the base")
	}
	if info.Dirty {
		g.Incomplete = append(g.Incomplete, "work left uncommitted")
	}
	if !*report.VisiblePassed {
		g.Incomplete = append(g.Incomplete, "visible tests fail at head")
	}
	g.Complete = len(g.Incomplete) == 0
	return g
}

// commentDensity reads the diff from base to head outside .bushi/ and returns, over the added non-blank lines of
// code files (commentStyle), the percent that are comments, or nil when no such line was added or the diff fails.
// Other files are left out, since a Markdown heading or a changelog line starting with # is not a comment.
func commentDensity(repo, base, head string) *float64 {
	out, err := exec.Command("git", "-C", repo, "diff", "--no-color", "--no-ext-diff", "--no-textconv", "-U0", base, head,
		"--", ":(top,exclude).bushi").Output()
	if err != nil {
		return nil
	}
	var added, comments int
	inHunk, style, closing, prev, fileStart := false, "", "", "", false
	for _, line := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			inHunk, style = false, ""
		case !inHunk && strings.HasPrefix(line, "+++ "):
			style = commentStyle(diffPath(strings.TrimPrefix(line, "+++ ")))
		case strings.HasPrefix(line, "@@"):
			inHunk, closing, prev = true, "", ""
			fileStart = strings.Contains(line, " +1,") || strings.Contains(line, " +1 ")
		case inHunk && style != "" && strings.HasPrefix(line, "+"):
			text := strings.TrimSpace(line[1:])
			if text == "" {
				continue
			}
			added++
			if commentLine(style, text, &closing, strings.HasSuffix(prev, ":") || prev == "" && fileStart) {
				comments++
			}
			prev = text
		}
	}
	if added == 0 {
		return nil
	}
	d := 100 * float64(comments) / float64(added)
	return &d
}

// commentStyle names how a code file comments, by its extension: "#" for shell, Ruby and Perl, "py" for Python
// (# and docstrings), "//" for the C family, Go, JavaScript and the like (// and /* */); "" for any other file.
func commentStyle(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".py", ".pyi":
		return "py"
	case ".sh", ".bash", ".zsh", ".rb", ".pl":
		return "#"
	case ".go", ".c", ".h", ".cc", ".cpp", ".hpp", ".cs", ".java", ".kt", ".kts", ".scala", ".swift", ".rs",
		".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".php", ".dart":
		return "//"
	}
	return ""
}

// diffPath is the new file's path from a "+++ " line: git ends a path holding a space with a tab and quotes one
// holding other special characters.
func diffPath(p string) string {
	p = strings.TrimSuffix(p, "\t")
	if u, err := strconv.Unquote(p); err == nil {
		p = u
	}
	return strings.TrimPrefix(p, "b/")
}

// commentLine reports whether an added, trimmed line of a file in style is a comment. closing holds the token
// that ends a block comment or docstring an earlier added line of the hunk opened, so the lines inside count.
// A Python triple quote opens a docstring only where one can stand (docAllowed: after a line ending in ":" or
// at the top of a file), since elsewhere it may close an ordinary string such as an SQL query.
func commentLine(style, text string, closing *string, docAllowed bool) bool {
	if *closing != "" {
		if strings.Contains(text, *closing) {
			*closing = ""
		}
		return true
	}
	if style == "//" {
		if strings.HasPrefix(text, "/*") {
			if !strings.Contains(text[2:], "*/") {
				*closing = "*/"
			}
			return true
		}
		return strings.HasPrefix(text, "//")
	}
	if style == "py" && docAllowed {
		for _, q := range []string{`"""`, "'''"} {
			for _, p := range []string{"", "r", "R"} {
				if strings.HasPrefix(text, p+q) {
					if !strings.Contains(text[len(p)+len(q):], q) {
						*closing = q
					}
					return true
				}
			}
		}
	}
	return strings.HasPrefix(text, "#")
}

// ReadGrade reads the grade.json GradeRuns wrote in a run directory.
func ReadGrade(dir string) (Grade, error) {
	var g Grade
	data, err := os.ReadFile(filepath.Join(dir, "grade.json"))
	if err != nil {
		return g, err
	}
	if err := json.Unmarshal(data, &g); err != nil {
		return g, fmt.Errorf("%s: %w", filepath.Join(dir, "grade.json"), err)
	}
	return g, nil
}

// GradeTotals turns a grade into the outcome rows CompareRuns adds after the cost rows; -1 marks a value the
// run lacks (an ungradable run, no feature tests, no added lines).
func GradeTotals(g Grade) []Metric {
	feature, escapes, complete, density := -1.0, -1.0, -1.0, -1.0
	if g.Ungradable == "" {
		feature, escapes, complete = rate(g.FeaturePassed, g.FeatureTotal), float64(g.Escapes), float64(b2i(g.Complete))
	}
	if g.CommentDensity != nil {
		density = *g.CommentDensity
	}
	return []Metric{
		{"feature tests passed (%)", feature, false},
		{"regressions escaped", escapes, false},
		{"complete", complete, false},
		{"comment density (%)", density, false},
	}
}

// WriteGrades prints one row per run and a summary.
func WriteGrades(w io.Writer, grades []Grade) {
	var feature, featureTotal, escaped, complete, ungradable int
	fmt.Fprintf(w, "%-12s  %-9s  %-10s  %-8s  %s\n", "run", "feature", "escapes", "comments", "complete")
	for _, g := range grades {
		if g.Ungradable != "" {
			ungradable++
			fmt.Fprintf(w, "%-12s  ungradable: %s\n", g.Run, g.Ungradable)
			continue
		}
		feature += g.FeaturePassed
		featureTotal += g.FeatureTotal
		if g.Escapes > 0 {
			escaped++
		}
		done := "yes"
		if g.Complete {
			complete++
		} else {
			done = "no: " + strings.Join(g.Incomplete, ", ")
		}
		comments := "n/a"
		if g.CommentDensity != nil {
			comments = fmt.Sprintf("%.0f%%", *g.CommentDensity)
		}
		fmt.Fprintf(w, "%-12s  %-9s  %-10s  %-8s  %s\n", g.Run, fmt.Sprintf("%d/%d", g.FeaturePassed, g.FeatureTotal),
			fmt.Sprintf("%d/%d", g.Escapes, g.RegressionTotal), comments, done)
	}
	graded := len(grades) - ungradable
	fmt.Fprintf(w, "feature tests passed: %d/%d; runs with an escaped regression: %d of %d; complete: %d of %d; ungradable: %d\n",
		feature, featureTotal, escaped, graded, complete, graded, ungradable)
}
