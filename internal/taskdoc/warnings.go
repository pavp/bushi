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
	tasks, done := 0, 0
	for _, l := range body["Tasks"] {
		if m := taskLine.FindStringSubmatch(l.text); m != nil {
			tasks++
			if m[1] == "x" {
				done++
			}
			for _, s := range specRefs(m[3]) {
				referenced[s] = true
			}
		}
	}
	if tasks > 0 {
		for _, l := range body["Specs"] {
			if m := specLine.FindStringSubmatch(l.text); m != nil && !l.fenced && !referenced[m[1]] {
				r.warnf(l.n, "%s is not referenced by any task; reference it from a task or record in ## Log why it is dropped", m[1])
			}
		}
	}
	if tasks > 0 && done == tasks {
		lastKind, lastLine := "", 0
		for _, l := range body["Log"] {
			if m := logLine.FindStringSubmatch(l.text); m != nil {
				lastKind, lastLine = m[3], l.n
			}
		}
		if lastKind != "evidence" && lastKind != "user" {
			r.warnf(lastLine, "every task is [x] but the closing proof is missing; append an evidence entry with the observed result (command, exit code, counts)")
		}
	}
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

<!-- Goal: two or three lines here, before ## Specs. -->

## Specs

<!-- - S1: <the user's exact words, verbatim, never summarized>; indent continuation lines. -->

## Scope

<!-- - In: <what is in>. - Out: <what is out>. - Constraint: <constraints>. -->

## Tasks

<!-- - [ ] T1 S1 <name>: <what>. Route: inline. (or Route: delegated.) Mark [x] only after its checks were observed, appending Commit <sha>. (or No commit: evidence L<n>. for a run-only task) -->

## Notes

## Log

<!-- - L1 <YYYY-MM-DD> user: <the original request, verbatim>. Kinds: user, decision, evidence, change, blocker, checkpoint (a stop the user asked for, open until a later entry says "closes L<n>"), note; optional [T#,S#] before the colon. Append-only. -->
<!-- Slices rows, under slices: in the frontmatter: "  - <number> <name> <tasks as T1,T2> <start sha>"; omit the start sha until the slice starts. -->
<!-- substacks: empty until answered; load bushi-slice-plan and answer by its substack rule; once slices has more than %[9]d rows, write none or the slices each substack ends after, ascending (2,4), with the reason as a decision line in ## Log. -->
`, s.Name, s.Branch, s.Base, s.BaseCommit, s.Test, s.Created, s.Budget, s.BudgetSource, content.SubstackSlices)
}
