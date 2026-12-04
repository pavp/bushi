package claude

import (
	"errors"
	"fmt"
	"os"
	"regexp"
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
	// A task outside the thread's slices would enter its approved plan without the coordinator's; the IDs come
	// from the same reading the plan's fingerprint uses, so no task line form escapes the check.
	for _, task := range taskdoc.Tasks(worker) {
		if id := task.ID; !listed[id] {
			return fmt.Errorf("task %s is in none of the thread's slices", id)
		}
	}
	return nil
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
