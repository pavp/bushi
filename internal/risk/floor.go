package risk

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/taskdoc"
)

var (
	instructionText = regexp.MustCompile(`(^|/)(SKILL|AGENTS|CLAUDE)\.md$|\.md\.tmpl$|(^|/)(skills|agents|prompts|output-styles)/.*\.(md|txt)$`)
	uiFile          = regexp.MustCompile(`\.(tsx|jsx|vue|svelte|css|scss|sass|less|html)$`)
)

// FloorWarnings warns when a task document's check kinds sit below what its branch changed since
// base-commit: instruction text needs a walk spec and UI files a same, demo or walk spec, unless a Log
// decision line reads "decision: floor: <why>"; a commit declaring item 6 needs a spec above test. A document with no open
// task, or whose range git cannot resolve, passes.
func FloorWarnings(root string, src []byte) []taskdoc.Finding {
	branch, base := taskdoc.FrontmatterValue(src, "branch"), taskdoc.FrontmatterValue(src, "base-commit")
	if branch == "" || base == "" || !slices.ContainsFunc(taskdoc.Tasks(src), func(t taskdoc.Task) bool { return !t.Done }) {
		return nil
	}
	out, err := exec.Command("git", "-C", root, "diff", "--name-only", base+"..."+branch).Output()
	if err != nil {
		return nil
	}
	kinds := taskdoc.SpecKinds(src)
	has := func(want ...string) bool {
		for _, k := range kinds {
			if slices.Contains(want, k) {
				return true
			}
		}
		return false
	}
	line := specsLine(src)
	var found []taskdoc.Finding
	var instr, ui []string
	for _, p := range strings.Fields(string(out)) {
		switch {
		case IsInstructionText(p):
			instr = append(instr, p)
		case uiFile.MatchString(p):
			ui = append(ui, p)
		}
	}
	logged := taskdoc.DecisionMentions(src, "decision: floor:")
	if len(instr) > 0 && !has("walk") && !logged {
		found = append(found, taskdoc.Finding{Line: line, Text: fmt.Sprintf("this branch changes instruction text (%s) but no spec is [walk]; tag the spec it serves [walk], or record why not in ## Log as \"- L<n> <date> decision: floor: <why>\"", shown(instr))})
	}
	if len(ui) > 0 && !has("same", "demo", "walk") && !logged {
		found = append(found, taskdoc.Finding{Line: line, Text: fmt.Sprintf("this branch changes UI files (%s) but no spec is [same], [demo] or [walk]; raise the spec it serves, or record why not in ## Log as \"- L<n> <date> decision: floor: <why>\", such as no visible surface touched", shown(ui))})
	}
	if has("test") && !has("same", "demo", "walk") {
		if c := itemSixCommit(root, base, branch); c != "" {
			found = append(found, taskdoc.Finding{Line: line, Text: fmt.Sprintf("commit %s declares Risk: item 6 (no test would catch a regression) but every spec is [test]; raise the kind of the spec it serves", c)})
		}
	}
	return found
}

// IsInstructionText reports whether path holds text an agent follows.
func IsInstructionText(path string) bool { return instructionText.MatchString(path) }

// CheckDir validates the task documents in dir like taskdoc.CheckDirWith and adds each one's FloorWarnings.
func CheckDir(dir string, lim taskdoc.Limits) (map[string]taskdoc.Result, error) {
	results, err := taskdoc.CheckDirWith(dir, lim)
	root := filepath.Dir(filepath.Dir(dir))
	for p, r := range results {
		if src, rerr := os.ReadFile(p); rerr == nil {
			r.Warnings = append(r.Warnings, FloorWarnings(root, src)...)
			results[p] = r
		}
	}
	return results, err
}

// itemSixCommit names the first commit of the range whose Risk trailer or stored declaration names item 6. A
// store it cannot read leaves the trailers alone: the floor only warns.
func itemSixCommit(root, base, branch string) string {
	out, err := exec.Command("git", "-C", root, "log", "--format=%h%x00%H%x00%ae%x00%at%x00%B%x1e", base+".."+branch).Output()
	if err != nil {
		return ""
	}
	stored, _ := LoadRepo(root)
	for _, entry := range strings.Split(string(out), "\x1e") {
		f := strings.SplitN(strings.TrimSpace(entry), "\x00", 5)
		if len(f) != 5 {
			continue
		}
		at, _ := strconv.ParseInt(f[3], 10, 64)
		items, _ := Trailer(f[4])
		storedItems, _ := LookupCommit(stored, f[1], f[2], at)
		if slices.Contains(items, 6) || slices.Contains(storedItems, 6) {
			return f[0]
		}
	}
	return ""
}

func specsLine(src []byte) int {
	for i, l := range strings.Split(string(src), "\n") {
		if l == "## Specs" {
			return i + 1
		}
	}
	return 1
}

func shown(paths []string) string {
	if len(paths) > 3 {
		return strings.Join(paths[:3], ", ") + fmt.Sprintf(" and %d more", len(paths)-3)
	}
	return strings.Join(paths, ", ")
}
