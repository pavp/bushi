package claude

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/taskdoc"
)

// planOutline lists what the user approves in a plan, one line each: its slices with their tasks, any other task, how it
// publishes and, once picked, its delivery.
func planOutline(src []byte) []string {
	var lines []string
	rows := taskdoc.SliceRows(src)
	sliced := map[string]bool{}
	for i, ids := range taskdoc.SliceTasks(src) {
		for _, id := range ids {
			sliced[id] = true
		}
		lines = append(lines, fmt.Sprintf("slice %d (%s)", rows[i].Number, strings.Join(ids, ", ")))
	}
	for _, t := range taskdoc.Tasks(src) {
		if !sliced[t.ID] {
			lines = append(lines, "task "+t.ID+" in no slice")
		}
	}
	lines = append(lines, "publish "+taskdoc.Publish(src))
	if subs, ok := taskdoc.Substacks(src); ok {
		for _, s := range subs {
			lines = append(lines, fmt.Sprintf("substack %s", s))
		}
	}
	if d := taskdoc.FrontmatterValue(src, "delivery"); d != "" {
		lines = append(lines, deliveryLine+d)
	}
	return lines
}

// planCheck is planWaits, and once nothing waits the change of an approved plan the user was not told about.
func planCheck(cwd, dir, session, again, event string) (problem, error) {
	reason, err := planWaits(cwd, dir, session, again, event)
	if reason != "" {
		rememberPlan(dir, session, cwd)
	}
	if err != nil || reason != "" {
		return problem{rulePlanGate, reason}, err
	}
	return problem{rulePlanChanged, planChange(cwd, dir)}, nil
}

// planChange names what changed in the plan of cwd's branch since the user released it or was last told; it writes
// nothing, since the call may still be refused.
func planChange(cwd, dir string) string {
	if optedOut(dir, config.OptOutPlanGate) {
		return ""
	}
	st, _, doc, src := approvedPlan(cwd)
	if doc == "" || finished(src) {
		return ""
	}
	was, now := st[doc].Agreed, planOutline(src)
	missing := func(from, in []string) (out []string) {
		for _, l := range from {
			if !slices.Contains(in, l) {
				out = append(out, l)
			}
		}
		return out
	}
	var parts []string
	if added := missing(now, was); len(added) > 0 {
		parts = append(parts, "now "+strings.Join(added, ", "))
	}
	if gone := missing(was, now); len(gone) > 0 {
		parts = append(parts, "before "+strings.Join(gone, ", "))
	}
	if len(parts) == 0 {
		return ""
	}
	root, _ := gitOutput(cwd, "rev-parse", "--show-toplevel")
	return fmt.Sprintf("the plan the user approved in %s changed: %s. Unless they already agreed to it, tell the user in your next report what changed and why; this comes once per change, and nothing waits for it", relTo(realPath(root), doc), strings.Join(parts, "; "))
}

const deliveryLine = "delivery "

func isDelivery(line string) bool { return strings.HasPrefix(line, deliveryLine) }

// approvedPlan returns the gate state with the released plan of cwd's branch settled in it, the state's file, and the
// plan's document and text; doc is empty when there is none this bushi may write.
func approvedPlan(cwd string) (st map[string]planApproval, file, doc string, src []byte) {
	file, ok := planGateFile(cwd)
	if !ok {
		return nil, "", "", nil
	}
	st, err := loadPlanGate(file)
	if err != nil || laterGeneration(st) > 0 {
		return nil, "", "", nil
	}
	doc, _, _ = resolvePlan(cwd, st)
	src, err = os.ReadFile(doc)
	if err != nil || len(taskdoc.SliceRows(src)) == 0 {
		return nil, "", "", nil
	}
	prev, known, _ := planState(st, doc, src)
	a, keep := settle(prev, known, src)
	if !known || !keep || !a.Approved {
		return nil, "", "", nil
	}
	st[doc] = a
	return st, file, doc, src
}

// notePlanChange records that the change of the plan of each of dirs was told: when it refused the call itself, or
// when the call runs with its notice.
func notePlanChange(event string, refused, notices []problem, dirs ...string) {
	if !slices.Contains(rulesOf(refused), rulePlanChanged) && (len(refused) > 0 || !slices.Contains(rulesOf(notices), rulePlanChanged)) {
		return
	}
	for _, dir := range dirs {
		file, ok := planGateFile(dir)
		if !ok {
			continue
		}
		func() {
			defer lockState(file)()
			st, _, doc, src := approvedPlan(dir)
			if doc == "" {
				return
			}
			a := st[doc]
			a.Agreed = planOutline(src)
			st[doc] = a
			if err := savePlanGate(file, event, st); err != nil {
				logGate(event, err)
			}
		}()
	}
}

// mainThread empties the plan changes of ps inside a subagent, which cannot tell the user.
func mainThread(input agents.Event, ps []problem) []problem {
	for i := range ps {
		if input.AgentType != "" && ps[i].rule == rulePlanChanged {
			ps[i] = problem{}
		}
	}
	return ps
}
