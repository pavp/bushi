// Package taskdoc validates task documents: the frontmatter, the closed set of sections and their lines.
package taskdoc

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/content"
)

type Finding struct {
	Line int
	Text string
}

func (f Finding) String() string { return fmt.Sprintf("line %d: %s", f.Line, f.Text) }

// Result holds errors, which make a document invalid, and warnings, which never do.
type Result struct {
	Errors     []Finding
	Warnings   []Finding
	structural bool
}

func (r *Result) errorf(line int, format string, a ...any) {
	r.Errors = append(r.Errors, Finding{line, fmt.Sprintf(format, a...)})
}

func (r *Result) warnf(line int, format string, a ...any) {
	r.Warnings = append(r.Warnings, Finding{line, fmt.Sprintf(format, a...)})
}

var Sections = []string{"Specs", "Scope", "Tasks", "Notes", "Log"}

var (
	keyLine   = regexp.MustCompile(`^([a-z][a-z-]*):(?: (.*))?$`)
	sliceLine = regexp.MustCompile(`^  - (.*)$`)
	sha       = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
	date      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	rangeVal  = regexp.MustCompile(`^(\d+)-(\d+)$`)
	taskList  = regexp.MustCompile(`^T[1-9]\d*(,T[1-9]\d*)*$`)
)

// Check validates the task document named name (the file name without .md).
func Check(name string, src []byte) Result { return CheckWith(name, src, DefaultLimits()) }

// CheckWith validates like Check, with the size warnings at lim.
func CheckWith(name string, src []byte, lim Limits) Result {
	var r Result
	lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	if len(lines) == 0 || lines[0] != "---" {
		r.errorf(1, "a task document must start with a --- frontmatter line; %s", frontmatterForm())
		r.structural = true
		return r
	}
	end := slices.Index(lines[1:], "---") + 1
	if end == 0 {
		r.errorf(1, "the frontmatter has no closing --- line; end it with --- before the goal and ## Specs")
		r.structural = true
		return r
	}
	checkFrontmatter(&r, name, lines[1:end], 2)
	body := checkBody(&r, lines[end+1:], end+2)
	specs := checkSpecs(&r, body["Specs"])
	tasks, cited := checkTasks(&r, body["Tasks"], specs)
	index := checkLog(&r, body["Log"], specs, tasks)
	checkCitations(&r, cited, index)
	checkMisplaced(&r, body)
	checkWarnings(&r, body)
	checkSliceOrder(&r, src, body["Tasks"])
	checkSliceCoverage(&r, src, lines[1:end], body["Tasks"])
	checkForecasts(&r, src, lines[1:end], body["Tasks"])
	checkSize(&r, name, src, withoutKept(body, index), lim)
	return r
}

func keyNames() []string {
	var keys []string
	for _, f := range content.TaskFrontmatter {
		keys = append(keys, f.Key)
	}
	return keys
}

func frontmatterForm() string {
	return "the keys, in this order, are " + strings.Join(keyNames(), ", ") + ", each written as \"key: value\""
}

func checkFrontmatter(r *Result, name string, lines []string, first int) {
	known := keyNames()
	values := map[string]string{}
	lineOf := map[string]int{}
	var order []string
	var sliceRows []int
	inSlices := false
	for i, l := range lines {
		n := first + i
		if m := sliceLine.FindStringSubmatch(l); m != nil && inSlices {
			sliceRows = append(sliceRows, n)
			continue
		}
		m := keyLine.FindStringSubmatch(l)
		if m == nil {
			r.errorf(n, "%q is not a frontmatter line; %s, and slices rows as \"  - <number> <name> <tasks>\"", l, frontmatterForm())
			continue
		}
		key := m[1]
		inSlices = key == "slices"
		if !slices.Contains(known, key) {
			r.errorf(n, "unknown frontmatter key %q; %s; record anything else in ## Notes or ## Log", key, frontmatterForm())
			continue
		}
		if _, dup := values[key]; dup {
			r.errorf(n, "frontmatter key %q appears more than once; keep one", key)
			continue
		}
		values[key] = strings.TrimSpace(m[2])
		lineOf[key] = n
		order = append(order, key)
	}
	for _, k := range known {
		if _, ok := values[k]; !ok && !content.OptionalTaskKeys[k] {
			r.errorf(first-1, "the frontmatter lacks key %q; %s", k, frontmatterForm())
		}
	}
	var want []string
	for _, k := range known {
		if _, ok := values[k]; ok {
			want = append(want, k)
		}
	}
	for i := range order {
		if order[i] != want[i] {
			r.errorf(lineOf[order[i]], "frontmatter key %q is out of order; %s", order[i], frontmatterForm())
			break
		}
	}
	checkValues(r, name, values, lineOf)
	checkSlices(r, lines, first, sliceRows)
	checkSubstacks(r, values, lineOf, len(sliceRows))
}

// checkSubstacks validates the slices each substack ends after, and asks a long plan to answer.
func checkSubstacks(r *Result, v map[string]string, line map[string]int, slices int) {
	val := v["substacks"]
	if val == "" && slices > content.SubstackSlices {
		r.warnf(line["slices"], "this slice plan has more than %d slices and no substacks answer; load bushi-slice-plan and answer by its substack rule; write substacks: with the slices each substack ends after (for example 2,4) or none, and the reason as a decision line in ## Log", content.SubstackSlices)
	}
	if v["publish"] == "substack" {
		if _, ok := SubstackCuts(val, slices); !ok {
			r.errorf(line["publish"], "publish: substack needs substacks to list the slices each substack ends after (for example 2,4); write end or slice, or cut the plan into substacks first")
		}
	}
	if val == "" || val == "none" {
		return
	}
	if _, ok := SubstackCuts(val, slices); !ok {
		r.errorf(line["substacks"], "substacks: %q is invalid; write none, or the slices each substack ends after as ascending numbers below the last slice (%d), for example 2,4", val, slices)
	}
}

// checkForecasts warns once, on the slices line, about the rows that have neither a start sha nor a
// forecast, while a task is open.
func checkForecasts(r *Result, src []byte, frontmatter []string, tasks []bodyLine) {
	open := slices.ContainsFunc(tasks, func(l bodyLine) bool {
		m := taskFields(l.text)
		return m != nil && m[1] != "x" && m[1] != "-"
	})
	if !open {
		return
	}
	var missing []string
	for _, row := range SliceRows(src) {
		if row.Start == "" && row.Forecast == "" {
			missing = append(missing, strconv.Itoa(row.Number))
		}
	}
	if len(missing) == 0 {
		return
	}
	subject := "slices " + strings.Join(missing, ", ") + " have"
	if len(missing) == 1 {
		subject = "slice " + missing[0] + " has"
	}
	for i, l := range frontmatter {
		if m := keyLine.FindStringSubmatch(l); m != nil && m[1] == "slices" {
			r.warnf(i+2, "%s no forecast; write each unstarted slice's forecast as <low>-<high> on its row (bushi-slice-plan)", subject)
			return
		}
	}
}

// SubstackCuts parses a substacks list into the slices each substack ends after; ok is false
// unless they are ascending numbers below the last slice.
func SubstackCuts(val string, slices int) (cuts []int, ok bool) {
	prev := 0
	for _, f := range strings.Split(val, ",") {
		n, err := strconv.Atoi(f)
		if err != nil || n <= prev || n >= slices {
			return nil, false
		}
		cuts = append(cuts, n)
		prev = n
	}
	return cuts, true
}

func checkValues(r *Result, name string, v map[string]string, line map[string]int) {
	check := func(key string, ok func(string) bool, format string, a ...any) {
		if val, present := v[key]; present && !ok(val) {
			r.errorf(line[key], "%s: %q is invalid; "+format, append([]any{key, val}, a...)...)
		}
	}
	nonEmpty := func(s string) bool { return s != "" }
	check("task", func(s string) bool { return s == name }, "it must equal the file name without .md, %q", name)
	check("branch", nonEmpty, "write the feature branch name")
	check("base", nonEmpty, "write the branch the feature branch starts from")
	check("base-commit", sha.MatchString, "write the sha of base when the branch was created (git rev-parse --short <base>)")
	check("created", date.MatchString, "write the creation date as YYYY-MM-DD")
	check("budget", ValidBudget, "write the changed lines per slice as a positive number, or exception with the reason in ## Log")
	check("budget-source", func(s string) bool { return s == "default" || s == "user" }, "write default or user")
	check("forecast", func(s string) bool { return s == "" || validRange(s) }, "write the forecast as low-high changed lines, for example 300-500, or leave it empty until you show it")
	check("delivery", func(s string) bool { return s == "" || s == "stacked" || s == "chain" }, "write stacked or chain, or leave it empty until the user approves the slice plan and picks its strategy")
	check("publish", func(s string) bool { return s == "" || s == "end" || s == "slice" || s == "substack" }, "write end, slice or substack, or leave it empty, which means substack when substacks lists cuts and end otherwise; write slice only when the user asked for each PR to open as its slice passes, with their words in ## Log")
	check("slices", func(s string) bool { return s == "" }, "leave the slices value empty and write one row per slice below it")
	if val, ok := v["test"]; ok && val == "" {
		r.warnf(line["test"], "test is empty; write the command that runs the test suite")
	}
}

// validRange reports whether s is a low-high range with low at most high.
func validRange(s string) bool {
	m := rangeVal.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	lo, _ := strconv.Atoi(m[1])
	hi, _ := strconv.Atoi(m[2])
	return lo <= hi
}

// ValidBudget reports whether s is a budget a task document may give: a positive number or exception.
func ValidBudget(s string) bool {
	n, err := strconv.Atoi(s)
	return s == "exception" || err == nil && n > 0
}

func checkSlices(r *Result, lines []string, first int, rows []int) {
	const form = "write each row as \"  - <number> <name> <tasks as T1,T2> <start sha> [<low>-<high>] [budget=<n>]\""
	for i, n := range rows {
		f := strings.Fields(sliceLine.FindStringSubmatch(lines[n-first])[1])
		if len(f) < 3 || len(f) > 6 {
			r.errorf(n, "slice row %q has %d fields; %s, and omit the start sha until the slice starts", lines[n-first], len(f), form)
			continue
		}
		row, hasBudget, ok := rowTail(f[3:])
		tail := f[3:]
		if hasBudget {
			if !ValidBudget(row.Budget) {
				r.errorf(n, "slice budget %q is invalid; write budget=<n> with a positive number of changed lines, or budget=exception, with the user's words in ## Log", budgetToken+row.Budget)
			}
			tail = tail[:len(tail)-1]
		}
		if !ok && len(tail) > 2 {
			r.errorf(n, "slice row %q has %d fields; %s, and omit the start sha until the slice starts", lines[n-first], len(f), form)
			continue
		}
		if !ok {
			r.errorf(n, "slice row %q ends with %q; only a forecast <low>-<high> may sit beside the start sha, and only budget=<n> or budget=exception may follow them", lines[n-first], tail[len(tail)-1])
			continue
		}
		if row.Forecast != "" && !validRange(row.Forecast) {
			r.errorf(n, "slice forecast %q is inverted; write it as <low>-<high> changed lines with low at most high", row.Forecast)
		}
		if f[0] != strconv.Itoa(i+1) {
			r.errorf(n, "slice row number %q is out of sequence; slices are numbered 1, 2, 3, ... in order", f[0])
		}
		if !taskList.MatchString(f[2]) {
			r.errorf(n, "slice tasks %q are invalid; list them as T1,T2 with no spaces", f[2])
		}
		if len(tail) == 1 && row.Start == "" && row.Forecast == "" {
			r.errorf(n, "slice start sha %q is not a commit sha; write the sha once the slice starts, and until then omit the start sha (never a placeholder); a forecast goes as <low>-<high>", tail[0])
		}
	}
}

// withoutKept drops from the Log the entries bushi task compact kept below the archive line, so they
// never count toward taskLogEntries.
func withoutKept(body map[string][]bodyLine, index logIndex) map[string][]bodyLine {
	if len(index.kept) == 0 {
		return body
	}
	out := maps.Clone(body)
	out["Log"] = slices.DeleteFunc(slices.Clone(body["Log"]), func(l bodyLine) bool { return index.kept[l.n] })
	return out
}

// docBody returns the body lines of a document by section; it reports nothing, so call it on a valid
// document only.
func docBody(src []byte) map[string][]bodyLine {
	lines := strings.Split(string(src), "\n")
	end := slices.Index(lines[1:], "---") + 1
	return checkBody(&Result{}, lines[end+1:], end+2)
}

type bodyLine struct {
	n      int
	text   string
	fenced bool
}

func checkBody(r *Result, lines []string, first int) map[string][]bodyLine {
	body := map[string][]bodyLine{}
	current := ""
	last := -1
	seen := map[string]bool{}
	nonBlank := map[string]int{}
	inFence := false
	for i, l := range lines {
		n := first + i
		fence := strings.HasPrefix(l, "```")
		if fence {
			inFence = !inFence
		}
		switch {
		case inFence || strings.HasPrefix(l, "```"):
		case strings.HasPrefix(l, "<!--") && strings.HasSuffix(l, "-->"):
			continue
		case unclosedComment(l):
			// Markdown hides everything after an open comment up to the next -->, while this parser reads on.
			r.errorf(n, "%q opens an HTML comment that never closes on this line, so markdown hides everything below it; a comment is one whole line ending in -->: delete the leading \"<!-- \" if the line is content, or end the line with \" -->\" if it is a template hint", clip(strings.TrimSpace(l), 60))
		case strings.HasPrefix(l, "## "):
			title := strings.TrimSpace(l[3:])
			idx := slices.Index(Sections, title)
			switch {
			case idx < 0:
				r.errorf(n, "unknown section ## %s; %s; move it under ## Notes as ### %s", title, sectionOrder(), title)
				r.structural = true
				continue
			case seen[title]:
				r.errorf(n, "## %s appears more than once; each section appears once", title)
			case idx < last:
				r.errorf(n, "## %s is out of order; %s", title, sectionOrder())
			}
			seen[title] = true
			last = max(last, idx)
			current = title
			continue
		case strings.HasPrefix(l, "###"):
			if current != "Notes" {
				r.errorf(n, "%q: ### subsections are allowed only inside ## Notes; move it there or make it a plain line", l)
			}
		}
		if strings.TrimSpace(l) != "" {
			nonBlank[current]++
			body[current] = append(body[current], bodyLine{n, l, inFence || fence})
		}
	}
	end := first + len(lines) - 1
	for _, s := range Sections {
		if !seen[s] {
			r.errorf(end, "the document lacks ## %s; %s", s, sectionOrder())
			r.structural = true
		}
	}
	if nonBlank[""] == 0 {
		r.warnf(first, "the goal is missing; write three lines before ## Specs: a title saying what the user gains, Why: the problem today, Done when: what the user can do once it lands")
	}
	for _, s := range []string{"Specs", "Scope", "Tasks", "Log"} {
		if seen[s] && nonBlank[s] == 0 {
			r.warnf(end, "## %s is empty; fill it before the first source write", s)
		}
	}
	return body
}

func unclosedComment(l string) bool {
	rest, ok := strings.CutPrefix(strings.TrimLeft(l, " \t"), "<!--")
	return ok && !strings.Contains(rest, "-->")
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func sectionOrder() string {
	return "the sections are, in this order: ## Specs, ## Scope, ## Tasks, ## Notes, ## Log"
}
