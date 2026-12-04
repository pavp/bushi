package claude

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/taskdoc"
)

// ApproveThread records the plan of a thread's document, worker, as approved when the coordinator's plan in
// parent is approved as it reads now and each of worker's slice rows and their task lines match parent's, so a
// thread never asks the user again for a plan the user already approved.
func ApproveThread(cwd, parent, worker string) error {
	file, ok := planGateFile(cwd)
	if !ok {
		return errors.New(cwd + " is not in a git repository")
	}
	defer lockState(file)()
	parent, worker = realPath(parent), realPath(worker)
	psrc, err := os.ReadFile(parent)
	if err != nil {
		return err
	}
	wsrc, err := os.ReadFile(worker)
	if err != nil {
		return err
	}
	if taskdoc.FrontmatterValue(wsrc, "thread") == "" {
		return fmt.Errorf("%s has no thread: line", worker)
	}
	if taskdoc.FrontmatterValue(wsrc, "threads") != "" {
		return fmt.Errorf("%s carries threads:; a thread starts no threads", worker)
	}
	st, err := loadPlanGate(file)
	if err != nil {
		return err
	}
	p, delivery := st[parent], taskdoc.FrontmatterValue(psrc, "delivery")
	if !p.Approved || p.Delivery != delivery || p.Fingerprint != planFingerprint(psrc) {
		return fmt.Errorf("the plan in %s is not approved as it reads now", parent)
	}
	if err := sameSlices(psrc, wsrc); err != nil {
		return err
	}
	last := lastLogEntry(wsrc)
	st[worker] = planApproval{Fingerprint: planFingerprint(wsrc), Approved: true, Delivery: delivery, Mark: last, Seen: last}
	return savePlanGate(file, st)
}

// sameSlices names the first slice row of worker, or task line of its tasks, that differs from parent's.
func sameSlices(parent, worker []byte) error {
	plan := map[int]string{}
	ptasks := taskdoc.SliceTasks(parent)
	for i, r := range taskdoc.SliceRows(parent) {
		plan[r.Number] = r.Name + " " + strings.Join(ptasks[i], ",")
	}
	plines, wlines := taskLines(parent), taskLines(worker)
	wtasks := taskdoc.SliceTasks(worker)
	rows := taskdoc.SliceRows(worker)
	if len(rows) == 0 {
		return errors.New("the thread's document has no slices")
	}
	listed := map[string]bool{}
	for i, r := range rows {
		for _, id := range wtasks[i] {
			listed[id] = true
		}
		if plan[r.Number] != r.Name+" "+strings.Join(wtasks[i], ",") {
			return fmt.Errorf("slice %d differs from the coordinator's plan", r.Number)
		}
		for _, id := range wtasks[i] {
			if w, ok := wlines[id]; !ok || w != plines[id] {
				return fmt.Errorf("task %s of slice %d differs from the coordinator's plan", id, r.Number)
			}
		}
	}
	if err := sameKeys(parent, worker, rows); err != nil {
		return err
	}
	// A task outside the thread's slices would enter its approved plan without the coordinator's; the IDs come
	// from the same reading the plan's fingerprint uses, so no task line form escapes the check.
	for _, task := range taskdoc.Tasks(unfenced(worker)) {
		if id := task.ID; !listed[id] {
			return fmt.Errorf("task %s is in none of the thread's slices", id)
		}
	}
	return nil
}

// sameKeys names the first difference between worker's after: entries and ## Slices lines and parent's
// for worker's slices, compared as written: a thread holds exactly the coordinator's lines for its own
// slices, so it can neither widen its files nor carry a line a reader might take differently.
func sameKeys(parent, worker []byte, rows []taskdoc.SliceRow) error {
	own := map[int]bool{}
	var nums []int
	for _, r := range rows {
		own[r.Number] = true
		nums = append(nums, r.Number)
	}
	if _, err := taskdoc.AfterDeps(taskdoc.FrontmatterValue(worker, "after"), nums, true); err != nil {
		return errors.New("the thread's after: does not validate")
	}
	if !slices.Equal(ownLines(strings.Fields(taskdoc.FrontmatterValue(parent, "after")), own, ":"), strings.Fields(taskdoc.FrontmatterValue(worker, "after"))) {
		return fmt.Errorf("the after entries of slice %s differ from the coordinator's plan", joinNums(nums))
	}
	want, got := ownLines(taskdoc.SliceSectionLines(parent, false), own, " "), taskdoc.SliceSectionLines(worker, true)
	for n := range taskdoc.SliceSurfaces(worker) {
		if !own[n] {
			return fmt.Errorf("## Slices names slice %d, which the thread does not hold", n)
		}
	}
	for i := range max(len(want), len(got)) {
		if i >= len(want) || i >= len(got) || want[i] != got[i] {
			return fmt.Errorf("the ## Slices lines of slice %s differ from the coordinator's plan", joinNums(nums))
		}
	}
	return nil
}

// ownLines keeps the entries whose leading slice number, ended by sep, is one of own.
func ownLines(entries []string, own map[int]bool, sep string) []string {
	var out []string
	for _, e := range entries {
		head, _, _ := strings.Cut(strings.TrimPrefix(e, "- "), sep)
		if n, err := strconv.Atoi(head); err == nil && own[n] && strconv.Itoa(n) == head {
			out = append(out, e)
		}
	}
	return out
}

func joinNums(nums []int) string {
	f := make([]string, len(nums))
	for i, n := range nums {
		f[i] = strconv.Itoa(n)
	}
	return strings.Join(f, ",")
}

// surfaceText is a slice's forecast and files as its ## Slices line writes them.
func surfaceText(s taskdoc.Surface) string {
	return fmt.Sprintf("%d-%d: %s", s.Low, s.High, strings.Join(s.Paths, ", "))
}

var taskLineText = regexp.MustCompile(`^- \[[ x?]\] (T[1-9]\d*) (.*)$`)

// taskLines maps each task ID to its line after the checkbox, which a thread may tick on its own.
func taskLines(src []byte) map[string]string {
	out := map[string]string{}
	for _, l := range strings.Split(string(unfenced(src)), "\n") {
		if m := taskLineText.FindStringSubmatch(l); m != nil {
			out[m[1]] = m[2]
		}
	}
	return out
}

// unfenced returns src without its fenced blocks: as in taskdoc's checkBody, a fenced line is never a task.
func unfenced(src []byte) []byte {
	var out []string
	fenced := false
	for _, l := range strings.Split(string(src), "\n") {
		if fence := strings.HasPrefix(l, "```"); fence || fenced {
			fenced = fenced != fence
			continue
		}
		out = append(out, l)
	}
	return []byte(strings.Join(out, "\n"))
}
