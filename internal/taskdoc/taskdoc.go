// Package taskdoc validates task documents: the frontmatter, the closed set of sections and their lines.
package taskdoc

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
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

// Sections are the sections every task document has, in order.
var Sections = []string{"Specs", "Scope", "Tasks", "Notes", "Log"}

// sectionsInOrder adds the optional ## Slices, each slice's files and forecast, before ## Notes.
var sectionsInOrder = []string{"Specs", "Scope", "Tasks", "Slices", "Notes", "Log"}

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
	checkSliceSection(&r, body["Slices"], rowNumbers(src), FrontmatterValue(src, "thread") != "")
	specs := checkSpecs(&r, body["Specs"])
	tasks, cited := checkTasks(&r, body["Tasks"], specs)
	index := checkLog(&r, body["Log"], specs, tasks)
	checkCitations(&r, cited, index)
	checkMisplaced(&r, body)
	checkWarnings(&r, body)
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
	checkSlices(r, lines, first, sliceRows, values)
	checkSubstacks(r, values, lineOf, len(sliceRows))
	_, thread := values["thread"]
	checkThreads(r, values, lineOf, len(sliceRows), thread)
	if _, err := AfterDeps(values["after"], sliceNumbers(lines, first, sliceRows), thread); err != nil {
		r.errorf(lineOf["after"], "after: entry %s is invalid; write each slice that needs other slices' work first as <slice>:<slices it needs>, separated by single spaces, each slice once and needing only lower-numbered slices of the plan in ascending order, for example 3:1 4:1,2", err)
	}
}

// checkThreads validates the thread sets: disjoint slices of the plan, each set inside one substack,
// and no two sets needing each other's slices through after.
func checkThreads(r *Result, v map[string]string, line map[string]int, n int, thread bool) {
	val, ok := v["threads"]
	if !ok || val == "" {
		return
	}
	if thread {
		r.errorf(line["threads"], "threads: a thread's document starts no threads; remove the line")
		return
	}
	sets, err := ThreadSets(val, n)
	if err != nil {
		r.errorf(line["threads"], "threads: %s; write the sets of slices that may each run as a thread, separated by single spaces, each set's slices ascending and comma-separated, each slice in at most one set, for example 1,2 3 4,5", err)
		return
	}
	if cuts, ok := SubstackCuts(v["substacks"], n); ok {
		for _, s := range sets {
			if i := sort.SearchInts(cuts, s[0]); i < len(cuts) && s[len(s)-1] > cuts[i] {
				r.errorf(line["threads"], "threads: set %q spans two substacks (one ends after slice %d); keep each set inside one substack", joinInts(s), cuts[i])
				return
			}
		}
	}
	deps, err := AfterDeps(v["after"], sequence(n), false)
	if err != nil {
		return
	}
	if a, b, ok := needEachOther(sets, deps); ok {
		r.errorf(line["threads"], "threads: sets %q and %q need each other's slices through after:, so neither can finish first; move slices so one set needs only the other's", joinInts(a), joinInts(b))
	}
}

// ThreadSets parses a threads value into its sets; the error names the first set or slice that is wrong.
func ThreadSets(val string, slices int) ([][]int, error) {
	var sets [][]int
	used := map[int]bool{}
	for _, e := range strings.Split(val, " ") {
		var set []int
		for _, f := range strings.Split(e, ",") {
			s, err := strconv.Atoi(f)
			if err != nil || strconv.Itoa(s) != f || s < 1 || len(set) > 0 && s <= set[len(set)-1] {
				return nil, fmt.Errorf("set %q is invalid", e)
			}
			if s > slices {
				return nil, fmt.Errorf("slice %d is not in the plan (%d slices)", s, slices)
			}
			if used[s] {
				return nil, fmt.Errorf("slice %d is in two sets", s)
			}
			used[s] = true
			set = append(set, s)
		}
		sets = append(sets, set)
	}
	return sets, nil
}

// needEachOther returns two sets that need each other's slices through after, directly or through
// other sets and the slices outside every set.
func needEachOther(sets [][]int, deps map[int][]int) (a, b []int, found bool) {
	of := map[int]int{}
	for i, set := range sets {
		for _, s := range set {
			of[s] = i + 1
		}
	}
	nodeOf := func(s int) int {
		if k := of[s]; k > 0 {
			return k
		}
		return -s
	}
	edges := map[int]map[int]bool{}
	for s, ds := range deps {
		for _, d := range ds {
			from, to := nodeOf(s), nodeOf(d)
			if from == to {
				continue
			}
			if edges[from] == nil {
				edges[from] = map[int]bool{}
			}
			edges[from][to] = true
		}
	}
	reach := func(from, to int) bool {
		seen := map[int]bool{}
		stack := []int{from}
		for len(stack) > 0 {
			x := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if x == to {
				return true
			}
			if seen[x] {
				continue
			}
			seen[x] = true
			for y := range edges[x] {
				stack = append(stack, y)
			}
		}
		return false
	}
	for i := range sets {
		for j := i + 1; j < len(sets); j++ {
			if reach(i+1, j+1) && reach(j+1, i+1) {
				return sets[i], sets[j], true
			}
		}
	}
	return nil, nil, false
}

func sequence(n int) []int {
	s := make([]int, n)
	for i := range s {
		s[i] = i + 1
	}
	return s
}

func joinInts(s []int) string {
	f := make([]string, len(s))
	for i, n := range s {
		f[i] = strconv.Itoa(n)
	}
	return strings.Join(f, ",")
}

func sliceNumbers(lines []string, first int, rows []int) []int {
	var nums []int
	for _, n := range rows {
		f := strings.Fields(sliceLine.FindStringSubmatch(lines[n-first])[1])
		if num, err := strconv.Atoi(f[0]); err == nil {
			nums = append(nums, num)
		}
	}
	return nums
}

// AfterDeps parses an after value into the slices each listed slice needs first. Each entry's slice
// must be one of rows and need only lower, ascending slices; in a thread's document (thread) those may
// lie outside its rows, which hold only the thread's own slices. The error quotes the first bad entry.
func AfterDeps(val string, rows []int, thread bool) (map[int][]int, error) {
	deps := map[int][]int{}
	if val == "" {
		return deps, nil
	}
	for _, e := range strings.Split(val, " ") {
		bad := fmt.Errorf("%q", e)
		slice, needs, ok := strings.Cut(e, ":")
		n, err := strconv.Atoi(slice)
		if !ok || err != nil || strconv.Itoa(n) != slice || !slices.Contains(rows, n) || deps[n] != nil {
			return nil, bad
		}
		prev := 0
		for _, f := range strings.Split(needs, ",") {
			d, err := strconv.Atoi(f)
			if err != nil || strconv.Itoa(d) != f || d <= prev || d >= n || !thread && !slices.Contains(rows, d) {
				return nil, bad
			}
			deps[n] = append(deps[n], d)
			prev = d
		}
	}
	return deps, nil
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
	check("budget", func(s string) bool { n, err := strconv.Atoi(s); return s == "exception" || err == nil && n > 0 }, "write the changed lines per slice as a positive number, or exception with the reason in ## Log")
	check("budget-source", func(s string) bool { return s == "default" || s == "user" }, "write default or user")
	check("forecast", func(s string) bool {
		if s == "" {
			return true
		}
		m := rangeVal.FindStringSubmatch(s)
		if m == nil {
			return false
		}
		lo, _ := strconv.Atoi(m[1])
		hi, _ := strconv.Atoi(m[2])
		return lo <= hi
	}, "write the forecast as low-high changed lines, for example 300-500, or leave it empty until you show it")
	check("delivery", func(s string) bool { return s == "" || s == "stacked" || s == "chain" }, "write stacked or chain, or leave it empty until the user approves the slice plan and picks its strategy")
	check("publish", func(s string) bool { return s == "" || s == "end" || s == "slice" || s == "substack" }, "write end, slice or substack, or leave it empty, which means substack when substacks lists cuts and end otherwise; write slice only when the user asked for each PR to open as its slice passes, with their words in ## Log")
	check("slices", func(s string) bool { return s == "" }, "leave the slices value empty and write one row per slice below it")
	check("thread", func(s string) bool { n, err := strconv.Atoi(s); return err == nil && n > 0 }, "write the thread's number, a positive number, or leave the key out outside a thread's document")
	if val, ok := v["test"]; ok && val == "" {
		r.warnf(line["test"], "test is empty; write the command that runs the test suite")
	}
}

func checkSlices(r *Result, lines []string, first int, rows []int, v map[string]string) {
	const form = "write each row as \"  - <number> <name> <tasks as T1,T2> <start sha>\""
	_, thread := v["thread"]
	prev := 0
	for i, n := range rows {
		f := strings.Fields(sliceLine.FindStringSubmatch(lines[n-first])[1])
		if len(f) < 3 || len(f) > 4 {
			r.errorf(n, "slice row %q has %d fields; %s, and omit the start sha until the slice starts", lines[n-first], len(f), form)
			continue
		}
		// A thread's document holds only its own slices, under the numbers the coordinator's plan gave them.
		if num, err := strconv.Atoi(f[0]); thread && (err != nil || num <= prev) {
			r.errorf(n, "slice row number %q is not ascending; a thread's slices keep the coordinator plan's numbers, in ascending order", f[0])
		} else if thread {
			prev = num
		} else if f[0] != strconv.Itoa(i+1) {
			r.errorf(n, "slice row number %q is out of sequence; slices are numbered 1, 2, 3, ... in order", f[0])
		}
		if !taskList.MatchString(f[2]) {
			r.errorf(n, "slice tasks %q are invalid; list them as T1,T2 with no spaces", f[2])
		}
		if len(f) == 4 && !sha.MatchString(f[3]) {
			r.errorf(n, "slice start sha %q is not a commit sha; write the sha once the slice starts, and until then omit the start sha (never a placeholder)", f[3])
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
		case strings.HasPrefix(l, "## "):
			title := strings.TrimSpace(l[3:])
			idx := slices.Index(sectionsInOrder, title)
			switch {
			case idx < 0:
				r.errorf(n, "unknown section ## %s; %s; move it under ## Notes as ### %s", title, sectionOrder(), title)
				r.structural = true
				continue
			case seen[title]:
				r.errorf(n, "## %s appears more than once; each section appears once", title)
			case idx < last:
				r.errorf(n, "## %s is out of order; %s%s", title, sectionOrder(), slicesPlace(title))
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
		r.warnf(first, "the goal is missing; write a two- or three-line goal before ## Specs")
	}
	for _, s := range []string{"Specs", "Scope", "Tasks", "Log"} {
		if seen[s] && nonBlank[s] == 0 {
			r.warnf(end, "## %s is empty; fill it before the first source write", s)
		}
	}
	return body
}

// slicesPlace tells where the optional ## Slices goes, for an error about that section.
func slicesPlace(title string) string {
	if title != "Slices" {
		return ""
	}
	return "; the optional ## Slices goes between ## Tasks and ## Notes"
}

func sectionOrder() string {
	return "the sections are, in this order: ## Specs, ## Scope, ## Tasks, ## Notes, ## Log"
}
