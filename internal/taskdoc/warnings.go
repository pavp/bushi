package taskdoc

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/pavp/bushi/internal/content"
)

var statusTitle = regexp.MustCompile(`(?i)\d{4}-\d{2}-\d{2}|#\d+|\b(progress|status|next|remaining|current state|done|evidence)\b`)

func checkWarnings(r *Result, body map[string][]bodyLine) {
	for _, l := range body["Notes"] {
		if !l.fenced && strings.HasPrefix(l.text, "###") && statusTitle.MatchString(l.text) {
			r.warnf(l.n, "%q is history or status; record it as a Log entry, status comes from the task lines", l.text)
		}
	}
	referenced := map[string]bool{}
	// lastDone names the last done task citing a spec while every task citing it is done.
	lastDone, open := map[string]string{}, map[string]bool{}
	tasks, done := 0, 0
	for _, l := range body["Tasks"] {
		if m := taskFields(l.text); m != nil {
			tasks++
			if m[1] == "x" || m[1] == "-" {
				done++
			}
			for _, s := range specRefs(m[3]) {
				referenced[s] = true
				switch m[1] {
				case "x":
					lastDone[s] = m[2]
				case "-":
				default:
					open[s] = true
				}
			}
		}
	}
	evidenced, logged := map[string]bool{}, map[string]bool{}
	for _, l := range body["Log"] {
		// A decision entry tagged with a spec, the one that drops it, accounts for a spec no task cites.
		for _, ref := range decisionRefs(l.text) {
			logged[ref] = !l.fenced || logged[ref]
		}
		if _, refs, ok := evidenceEntry(l.text); ok {
			for _, ref := range refs {
				evidenced[ref] = true
			}
		}
	}
	for _, l := range body["Specs"] {
		m := specLine.FindStringSubmatch(l.text)
		if m == nil || l.fenced {
			continue
		}
		switch kind := m[2]; {
		case kind == "" && tasks > done:
			r.warnf(l.n, "%s has no check kind; tag it as \"- %s [test]: ...\" with none, test, same, demo or walk by how its criterion is checked (bushi-slice-plan), raising it freely and lowering it only on the user's word", m[1], m[1])
		case kind != "" && kind != "none" && lastDone[m[1]] != "" && !open[m[1]] && !evidenced[m[1]]:
			proof := "what was checked and the result"
			if kind == "test" {
				proof = "the test that asserts it and its result"
			}
			r.warnf(l.n, "%s is [%s] and %s, its last task, is done, but no evidence entry is tagged [%s]; append \"- L<n> <date> evidence [%s]: <%s>\"", m[1], kind, lastDone[m[1]], m[1], m[1], proof)
		}
	}
	if tasks > 0 {
		for _, l := range body["Specs"] {
			if m := specLine.FindStringSubmatch(l.text); m != nil && !l.fenced && !referenced[m[1]] && !logged[m[1]] {
				r.warnf(l.n, "%s is not referenced by any task; reference it from a task, or append \"- L<n> <date> decision [%s]: <why it is dropped>\"", m[1], m[1])
			}
		}
	}
	if everyTaskDone(body["Tasks"]) {
		lastKind, lastLine := "", 0
		for _, l := range body["Log"] {
			if m := logLine.FindStringSubmatch(l.text); m != nil {
				lastKind, lastLine = m[3], l.n
			}
		}
		if lastKind != "evidence" && lastKind != "user" {
			r.warnf(lastLine, "every task is [x] or [-] but the closing proof is missing; append an evidence entry with the observed result (command, exit code, counts)")
		}
	}
}

// evidenceEntry returns the ID and refs of an evidence Log entry; ok is false for any other line.
func evidenceEntry(text string) (id string, refs []string, ok bool) {
	m := logLine.FindStringSubmatch(text)
	if m == nil || m[3] != "evidence" {
		return "", nil, false
	}
	return m[1], strings.Split(m[4], ","), true
}

// decisionRefs returns the refs of a decision Log entry, empty for any other line.
func decisionRefs(text string) []string {
	m := logLine.FindStringSubmatch(text)
	if m == nil || m[3] != "decision" || m[4] == "" {
		return nil
	}
	return strings.Split(m[4], ",")
}

func everyTaskDone(lines []bodyLine) bool {
	tasks, done := 0, 0
	for _, l := range lines {
		if m := taskFields(l.text); m != nil {
			tasks++
			if m[1] == "x" || m[1] == "-" {
				done++
			}
		}
	}
	return tasks > 0 && done == tasks
}

// provingEntries returns the IDs of the Log entries task check reads as proof: the latest evidence
// entry tagged with each spec, the latest decision entry tagged with a spec no task cites (why it was
// dropped), the latest user or decision entry tagged with each [-] task and, once every task is done,
// the closing proof, the last evidence entry.
func provingEntries(body map[string][]bodyLine) map[string]bool {
	cited, droppedTasks := map[string]bool{}, map[string]bool{}
	for _, l := range body["Tasks"] {
		if m := taskFields(l.text); m != nil {
			for _, s := range specRefs(m[3]) {
				cited[s] = true
			}
			droppedTasks[m[2]] = m[1] == "-"
		}
	}
	latest, dropped := map[string]string{}, map[string]string{}
	last := ""
	for _, l := range body["Log"] {
		if !l.fenced {
			if m := logLine.FindStringSubmatch(l.text); m != nil {
				for _, ref := range decisionRefs(l.text) {
					if strings.HasPrefix(ref, "S") && !cited[ref] {
						dropped[ref] = m[1]
					}
				}
				if m[4] != "" && (m[3] == "user" || m[3] == "decision") {
					for _, ref := range strings.Split(m[4], ",") {
						if droppedTasks[ref] {
							dropped[ref] = m[1]
						}
					}
				}
			}
		}
		id, refs, ok := evidenceEntry(l.text)
		if !ok || l.fenced {
			continue
		}
		last = id
		for _, ref := range refs {
			if strings.HasPrefix(ref, "S") {
				latest[ref] = id
			}
		}
	}
	proving := map[string]bool{}
	for _, id := range latest {
		proving[id] = true
	}
	for _, id := range dropped {
		proving[id] = true
	}
	if last != "" && everyTaskDone(body["Tasks"]) {
		proving[last] = true
	}
	return proving
}

// Report renders the errors for the agent; a structural error adds the whole skeleton, since the agent may have no grammar in its prompt.
func (r Result) Report(name string) string {
	var b strings.Builder
	for _, f := range r.Errors {
		fmt.Fprintln(&b, f)
	}
	if r.structural {
		fmt.Fprintf(&b, "\nA valid task document has this shape:\n\n%s", Scaffold{
			Name: name, Branch: "<feature branch>", Base: "<branch it starts from>", BaseCommit: "<sha of base>",
			Test: "<test command>", Created: "<YYYY-MM-DD>", Budget: "<changed lines per slice>", BudgetSource: "default",
		}.Render())
	}
	return b.String()
}

type Scaffold struct {
	Name, Branch, Base, BaseCommit, Test, Created, Budget, BudgetSource string
}

// Render returns the unfilled task document; its HTML comment lines carry the line formats and the validator skips them.
func (s Scaffold) Render() string {
	return fmt.Sprintf(`---
task: %s
branch: %s
base: %s
base-commit: %s
test: %s
created: %s
budget: %s
budget-source: %s
forecast:
delivery:
publish:
substacks:
slices:
---

<!-- Slices rows, under slices: in the frontmatter: "  - <number> <name> <tasks as T1,T2> <start sha> [<low>-<high>] [budget=<n>|budget=exception]"; omit the start sha until the slice starts; <low>-<high> is the slice's own forecast, before or after the start sha; a slice's own budget overrides budget for that slice only. -->
<!-- substacks: empty until answered; load bushi-slice-plan and answer by its substack rule; once slices has more than %[9]d rows, write none or the slices each substack ends after, ascending (2,4), with the reason as a decision line in ## Log. -->

<!-- Goal: three lines before ## Specs, in plain words; no milestone codes and no process (who reviewed, strategy, branch names and PR numbers go in ## Log). -->
<!-- <Title: one sentence of at most 8 words saying what the user gains.> -->
<!-- Why: <the problem today, with one observed fact or the user's words>. -->
<!-- Done when: <what the user can do or see once it lands>. -->

## Specs

<!-- - S1 [test]: <the criterion: one observable result, in your words>. The check kind in brackets is none, test, same, demo or walk (bushi-slice-plan). -->
<!--   User: "<their exact words, verbatim, never summarized>" (or Assumption: <where it comes from>, when the user never said it; cite an analysis decision as (analysis D1)). -->

## Scope

<!-- - In: <what is in>. - Out: <what is out>. - Constraint: <constraints>. -->

## Tasks

<!-- Tasks in slice order; a task added later takes the next free ID and goes where its slice falls, never renumbered. -->
<!-- - [ ] T1 S1 <name>: <what>. Route: <inline|delegated>. Mark [x] only after its checks were observed, appending Commit <sha>. (or No commit: evidence L<n>. for a run-only task). A dropped task is [-] with a decision [T1] or user [T1] Log entry saying why. -->

## Notes

## Log

<!-- - L1 <YYYY-MM-DD> user: <the request that started the task, verbatim>; later user entries hold only words no spec quotes. Kinds: user, decision, evidence, change, blocker, checkpoint (a stop the user asked for, open until a later entry says "closes L<n>"), note, approval (the user's reply approving the slice plan, quoted word for word); optional [T#,S#] before the colon. Append-only. -->
`, s.Name, s.Branch, s.Base, s.BaseCommit, s.Test, s.Created, s.Budget, s.BudgetSource, content.SubstackSlices)
}
