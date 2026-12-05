package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Probes from the independent check of the substack gate, kept as regression tests.

const threeSliceDoc = `---
task: x
branch: feat/x
base: main
base-commit: BASE
test: go test ./...
created: 2026-12-02
budget: 400
budget-source: default
forecast: 500-700
delivery: DELIVERY
PUBLISHsubstacks: CUTS
slices:
  - 1 one T1
  - 2 two T2
  - 3 three T3
---

Goal.

## Specs

- S1 [test]: "x"

## Tasks

- [D1] T1 S1 one: a. Route: inline.
- [D2] T2 S1 two: b. Route: inline.
- [D3] T3 S1 three: c. Route: inline.

## Log

- L1 2026-12-02 user: "x"
`

// threeSlices is threeSliceDoc with the given delivery, publish value (none when empty) and substacks cuts,
// done marking each task done by an x in its position, and the Log lines appended after L1.
func threeSlices(delivery, publish, cuts, done string, lines ...string) string {
	s := strings.Replace(threeSliceDoc, "DELIVERY", delivery, 1)
	if publish != "" {
		publish = "publish: " + publish + "\n"
	}
	s = strings.Replace(s, "PUBLISH", publish, 1)
	s = strings.Replace(s, "CUTS", cuts, 1)
	for i := 0; i < 3; i++ {
		m := " "
		if i < len(done) && done[i] == 'x' {
			m = "x"
		}
		s = strings.Replace(s, "[D"+string(rune('1'+i))+"]", "["+m+"]", 1)
	}
	for _, l := range lines {
		s += l + "\n"
	}
	return s
}

func threeSliceRepo(t *testing.T) (string, string) {
	t.Helper()
	repo, doc := gateRepo(t, "")
	writeGateDoc(t, repo, doc, threeSlices("", "", "1,2", "   "))
	return repo, doc
}

// checkGatedActions stages a source change and checks that edits, writes, notebook edits, writer launches and
// commits are refused with the substack 1-1 refusal when refuse is set and let through otherwise, and that
// the task documents, other .bushi files, paths outside the repository, other agents and other git commands
// are always let through.
func checkGatedActions(t *testing.T, repo string, refuse bool) {
	t.Helper()
	stage(t, repo, "a.go", "package a\n")
	gated := map[string]string{
		"edit":     editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")),
		"write":    editRefusal(t, repo, "Write", filepath.Join(repo, "new", "dir", "b.go")),
		"notebook": editRefusal(t, repo, "NotebookEdit", filepath.Join(repo, "n.ipynb")),
		"launch":   launchDecision(t, repo, "bushi-writer", writerPrompt),
		"commit":   runPreToolUseBash(t, repo, commitA, ""),
	}
	for name, got := range gated {
		if refuse != strings.Contains(got, substackEntry) {
			t.Errorf("%s, refusal wanted %v: %q", name, refuse, got)
		}
	}
	for name, got := range map[string]string{
		"task document":     editRefusal(t, repo, "Edit", filepath.Join(repo, ".bushi", "tasks", "x.md")),
		"other .bushi file": editRefusal(t, repo, "Write", filepath.Join(repo, ".bushi", "analysis", "n.md")),
		"outside":           editRefusal(t, repo, "Write", filepath.Join(t.TempDir(), "o.go")),
		"other agent":       launchDecision(t, repo, "bushi-verifier", writerPrompt),
		"git status":        runPreToolUseBash(t, repo, "git status", ""),
	} {
		if got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// finishFirstOfThree approves the plan as L2 and marks T1 done with a note as L3, so substack 1-1 waits.
func finishFirstOfThree(t *testing.T) (string, string, []string) {
	t.Helper()
	repo, doc := threeSliceRepo(t)
	userSays(t, repo, "si, stacked")
	lines := []string{approval(2, "si, stacked")}
	writeGateDoc(t, repo, doc, threeSlices("stacked", "", "1,2", "   ", lines...))
	lines = append(lines, "- L3 2026-12-02 note: slice 1 done")
	writeGateDoc(t, repo, doc, threeSlices("stacked", "", "1,2", "x  ", lines...))
	return repo, doc, lines
}

func TestAWaitingSubstackRefusesOnlyGatedActionsOnSourcePaths(t *testing.T) {
	repo, _, _ := finishFirstOfThree(t)
	checkGatedActions(t, repo, true)
}

func TestAnyReplyQuotedAsTheSubstackAnswerOpensTheGate(t *testing.T) {
	for _, c := range []struct{ said, quoted string }{
		{"later", "later"}, {"luego", "luego"}, {"no", "no"}, {"ok", "ok"},
		{"Entregalo ahora por favor y sigue con el siguiente", "Entregalo ahora por favor"},
	} {
		t.Run(c.said, func(t *testing.T) {
			repo, doc, lines := finishFirstOfThree(t)
			userSays(t, repo, c.said)
			writeGateDoc(t, repo, doc, threeSlices("stacked", "", "1,2", "x  ", append(lines, substackAnswer(4, "1-1", c.quoted))...))
			if got := refused(t, repo); got != "" {
				t.Errorf("edit after the answer %q: %q", c.said, got)
			}
		})
	}
}

func TestAFinishedSliceIsNotGatedWithoutPublishBySubstack(t *testing.T) {
	for name, pc := range map[string][2]string{
		"publish end":    {"end", "1,2"},
		"publish slice":  {"slice", "1,2"},
		"no substacks":   {"", "NONE"},
		"substacks none": {"", "none"},
	} {
		t.Run(name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			doc3 := func(done string, lines ...string) string {
				s := threeSlices("stacked", pc[0], pc[1], done, lines...)
				return strings.Replace(s, "substacks: NONE\n", "", 1)
			}
			writeGateDoc(t, repo, doc, doc3("   "))
			userSays(t, repo, "si, stacked")
			writeGateDoc(t, repo, doc, doc3("   ", approval(2, "si, stacked")))
			writeGateDoc(t, repo, doc, doc3("x  ", approval(2, "si, stacked")))
			checkGatedActions(t, repo, false)
		})
	}
}

func TestThePlanGateOptOutLetsAWaitingSubstackThrough(t *testing.T) {
	repo, _, _ := finishFirstOfThree(t)
	optOutOfThePlanGate(t)
	checkGatedActions(t, repo, false)
}

func TestThePlansOwnRefusalsComeBeforeTheSubstacks(t *testing.T) {
	t.Run("unapproved plan with a finished substack", func(t *testing.T) {
		repo, doc := threeSliceRepo(t)
		writeGateDoc(t, repo, doc, threeSlices("", "", "1,2", "x  "))
		if got := refused(t, repo); !strings.Contains(got, "waits for the user's approval") || strings.Contains(got, "substack 1-1") {
			t.Errorf("edit: %q", got)
		}
	})
	t.Run("delivery changed after approval", func(t *testing.T) {
		repo, doc, lines := finishFirstOfThree(t)
		writeGateDoc(t, repo, doc, threeSlices("chain", "", "1,2", "x  ", lines...))
		if got := refused(t, repo); !strings.Contains(got, "says delivery: chain") || strings.Contains(got, "substack 1-1") {
			t.Errorf("edit with delivery: chain: %q", got)
		}
		writeGateDoc(t, repo, doc, threeSlices("", "", "1,2", "x  ", lines...))
		if got := refused(t, repo); !strings.Contains(got, "has no delivery line") || strings.Contains(got, "substack 1-1") {
			t.Errorf("edit without delivery: %q", got)
		}
	})
	t.Run("plan changed while the substack waits", func(t *testing.T) {
		repo, doc, lines := finishFirstOfThree(t)
		grown := strings.Replace(threeSlices("stacked", "", "1,2", "x  ", lines...), "  - 3 three T3\n", "  - 3 three T3\n  - 4 four T4\n", 1)
		grown = strings.Replace(grown, "## Log", "- [ ] T4 S1 four: d. Route: inline.\n\n## Log", 1)
		writeGateDoc(t, repo, doc, grown)
		if got := refused(t, repo); !strings.Contains(got, "changed since the user approved it") || strings.Contains(got, "substack 1-1") {
			t.Errorf("edit after the plan changed: %q", got)
		}
		userSays(t, repo, "si al plan nuevo")
		writeGateDoc(t, repo, doc, grown+approval(4, "si al plan nuevo")+"\n")
		if got := refused(t, repo); !strings.Contains(got, substackEntry) {
			t.Errorf("edit after the new plan's approval: %q", got)
		}
	})
}

func TestTheNextSubstackWaitsForItsOwnAnswer(t *testing.T) {
	repo, doc, lines := finishFirstOfThree(t)
	userSays(t, repo, "later")
	lines = append(lines, substackAnswer(4, "1-1", "later"))
	writeGateDoc(t, repo, doc, threeSlices("stacked", "", "1,2", "x  ", lines...))
	if got := refused(t, repo); got != "" {
		t.Errorf("edit after 1-1 was answered: %q", got)
	}
	const entry2 = `approval: substack 2-2: "<their reply, word for word>"`
	writeGateDoc(t, repo, doc, threeSlices("stacked", "", "1,2", "xx ", lines...))
	if got := refused(t, repo); !strings.Contains(got, entry2) {
		t.Errorf("edit once 2-2 is finished: %q", got)
	}
	// "later" was sent before 2-2 started waiting, so it cannot answer it.
	lines = append(lines, substackAnswer(5, "2-2", "later"))
	writeGateDoc(t, repo, doc, threeSlices("stacked", "", "1,2", "xx ", lines...))
	if got := refused(t, repo); !strings.Contains(got, entry2) {
		t.Errorf("edit after an answer quoting a prompt sent for 1-1: %q", got)
	}
	userSays(t, repo, "ahora")
	lines = append(lines, substackAnswer(6, "2-2", "ahora"))
	writeGateDoc(t, repo, doc, threeSlices("stacked", "", "1,2", "xx ", lines...))
	if got := refused(t, repo); got != "" {
		t.Errorf("edit after 2-2 was answered: %q", got)
	}
	writeGateDoc(t, repo, doc, threeSlices("stacked", "", "1,2", "xxx", lines...))
	if got := refused(t, repo); got != "" {
		t.Errorf("edit once every task is done: %q", got)
	}
}

func TestSkippingThePlanLeavesTheSubstackRefusal(t *testing.T) {
	repo, doc := threeSliceRepo(t)
	userSays(t, repo, "bushi skip plan")
	if got := refused(t, repo); got != "" {
		t.Errorf("edit after the skip: %q", got)
	}
	writeGateDoc(t, repo, doc, threeSlices("", "", "1,2", "x  "))
	if got := refused(t, repo); !strings.Contains(got, substackEntry) {
		t.Errorf("edit once 1-1 is finished: %q", got)
	}
	userSays(t, repo, "later")
	writeGateDoc(t, repo, doc, threeSlices("", "", "1,2", "x  ", substackAnswer(2, "1-1", "later")))
	if got := refused(t, repo); got != "" {
		t.Errorf("edit after the answer: %q", got)
	}
}

func TestAReplyToASubstackFinishedOutsideEditOrWriteAnswersIt(t *testing.T) {
	repo, doc := threeSliceRepo(t)
	userSays(t, repo, "si, stacked")
	lines := []string{approval(2, "si, stacked")}
	writeGateDoc(t, repo, doc, threeSlices("stacked", "", "1,2", "   ", lines...))
	// T1 marked done as a Bash command would, with no PostToolUse and no gate call before the user's reply.
	src := strings.Replace(threeSlices("stacked", "", "1,2", "x  ", lines...), "BASE", shortRef(t, repo, "main"), 1)
	if err := os.WriteFile(doc, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	userSays(t, repo, "later")
	writeGateDoc(t, repo, doc, threeSlices("stacked", "", "1,2", "x  ", append(lines, substackAnswer(3, "1-1", "later"))...))
	if got := refused(t, repo); got != "" {
		t.Errorf("edit after the first answer: %q", got)
	}
}
