package claude

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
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
	for _, task := range taskdoc.Tasks(worker) {
		if id := task.ID; !listed[id] {
			return fmt.Errorf("task %s is in none of the thread's slices", id)
		}
	}
	return nil
}

// sameKeys names the first of worker's slices whose after: entry or ## Slices line differs from parent's,
// or a ## Slices line of a slice the thread does not hold, which would widen the files it may edit.
func sameKeys(parent, worker []byte, rows []taskdoc.SliceRow) error {
	var nums []int
	for _, r := range taskdoc.SliceRows(parent) {
		nums = append(nums, r.Number)
	}
	pafter, perr := taskdoc.AfterDeps(taskdoc.FrontmatterValue(parent, "after"), nums, false)
	var wnums []int
	for _, r := range rows {
		wnums = append(wnums, r.Number)
	}
	wafter, werr := taskdoc.AfterDeps(taskdoc.FrontmatterValue(worker, "after"), wnums, true)
	if perr != nil || werr != nil {
		return errors.New("after: does not validate in the coordinator's or the thread's document")
	}
	psurf, wsurf := taskdoc.SliceSurfaces(parent), taskdoc.SliceSurfaces(worker)
	for n := range wsurf {
		if !slices.Contains(wnums, n) {
			return fmt.Errorf("## Slices names slice %d, which the thread does not hold", n)
		}
	}
	for _, n := range wnums {
		if !slices.Equal(pafter[n], wafter[n]) {
			return fmt.Errorf("slice %d's after entry differs from the coordinator's plan", n)
		}
		p, pok := psurf[n]
		w, wok := wsurf[n]
		if pok != wok || surfaceText(p) != surfaceText(w) {
			return fmt.Errorf("slice %d's ## Slices line differs from the coordinator's plan", n)
		}
	}
	return nil
}

// surfaceText is a slice's forecast and files as its ## Slices line writes them.
func surfaceText(s taskdoc.Surface) string {
	return fmt.Sprintf("%d-%d: %s", s.Low, s.High, strings.Join(s.Paths, ", "))
}

var taskLineText = regexp.MustCompile(`^- \[[ x?]\] (T[1-9]\d*) (.*)$`)

// taskLines maps each task ID to its line after the checkbox, which a thread may tick on its own.
func taskLines(src []byte) map[string]string {
	out := map[string]string{}
	for _, l := range strings.Split(string(src), "\n") {
		if m := taskLineText.FindStringSubmatch(l); m != nil {
			out[m[1]] = m[2]
		}
	}
	return out
}
