package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func vCommitRefusal(t *testing.T, repo string) string {
	t.Helper()
	stage(t, repo, "a.go", "package a\n")
	return runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, "")
}

// Commit backstop: publish: end while a substack waits.
func TestVPublishEndWhileSubstackWaitsRefusesCommit(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	writeGateDoc(t, repo, doc, withPublish(substackGateDoc(true, lines...), "end"))
	if got := vCommitRefusal(t, repo); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("commit: %q", got)
	}
}

// Same change written by Bash (no PostToolUse): gate settles on its own.
func TestVPublishEndByBashWhileSubstackWaitsRefuses(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	writeGateDocRaw(t, repo, doc, strings.Replace(substackGateDoc(true, lines...), "substacks: 1\n", "substacks: none\n", 1))
	if got := refused(t, repo); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("edit: %q", got)
	}
	if got := vCommitRefusal(t, repo); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("commit: %q", got)
	}
}

// Moving the cuts (substacks: 1 -> invalid / case variant of publish).
func TestVOtherPublishSpellingsRefuse(t *testing.T) {
	for name, ch := range map[string]func(string) string{
		"Substack case": func(s string) string { return withPublish(s, "Substack") },
		"bad cut":       func(s string) string { return strings.Replace(s, "substacks: 1\n", "substacks: 7\n", 1) },
		"garbage":       func(s string) string { return withPublish(s, "later") },
	} {
		t.Run(name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			lines := finishSubstack(t, repo, doc)
			writeGateDoc(t, repo, doc, ch(substackGateDoc(true, lines...)))
			if got := refused(t, repo); got == "" {
				t.Errorf("passed")
			}
		})
	}
}

// Unapproved plan: change publish, then the user's earlier reply approves it (deliberate deviation).
func TestVPublishChangeBeforeApprovalKeepsPrompts(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	writeGateDoc(t, repo, doc, withPublish(withLog(""), "slice"))
	writeGateDoc(t, repo, doc, withPublish(withLog("stacked", approval(2, "si, stacked")), "slice"))
	if a := docState(t, repo, doc); !a.Approved {
		t.Errorf("not approved: %+v", a)
	}
}

// Unapproved + skipped plan: publish change brings the refusal back; reverting restores the skip.
func TestVSkipThenPublishChangeThenRevert(t *testing.T) {
	repo, doc := gateRepo(t, "")
	writeGateDoc(t, repo, doc, substackGateDoc(false))
	userSays(t, repo, skipWords)
	writeGateDoc(t, repo, doc, withPublish(substackGateDoc(false), "end"))
	if got := refused(t, repo); got == "" {
		t.Fatal("publish change after skip passed")
	}
	if got := vCommitRefusal(t, repo); got == "" {
		t.Error("commit passed after skip + publish change")
	}
	writeGateDoc(t, repo, doc, substackGateDoc(false))
	if got := refused(t, repo); got != "" {
		t.Errorf("revert: %q", got)
	}
}

// Approved plan whose core changed (waiting) then publish change, then a user yes approves.
func TestVPlanDeltaThenPublishChangeThenApproval(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	grown := growPlan(substackGateDoc(true, lines...))
	writeGateDoc(t, repo, doc, grown)
	writeGateDoc(t, repo, doc, withPublish(grown, "end"))
	if got := refused(t, repo); !strings.Contains(got, "changed since the user approved it") {
		t.Fatalf("got %q", got)
	}
	userSays(t, repo, "si, agrega la tarea y publica al final")
	writeGateDoc(t, repo, doc, withPublish(grown, "end")+approval(4, "si, agrega la tarea y publica al final")+"\n")
	if got := refused(t, repo); got != "" {
		t.Errorf("after yes: %q", got)
	}
}

// Finished approved plan with cuts: a publish change waits like any change since approval.
func TestVFinishedPlanPublishChangeWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	all := strings.Replace(substackGateDoc(true, lines...), "- [ ] T2 ", "- [x] T2 ", 1)
	writeGateDoc(t, repo, doc, all)
	if got := refused(t, repo); got != "" {
		t.Fatalf("finished plan refused: %q", got)
	}
	writeGateDoc(t, repo, doc, withPublish(all, "end"))
	if got := refused(t, repo); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("finished + publish change: %q", got)
	}
}

// Legacy finished approved plan with cuts stays approved and is upgraded by the gate run alone.
func TestVLegacyFinishedPlanAdoptedByGate(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	all := strings.Replace(substackGateDoc(true, lines...), "- [ ] T2 ", "- [x] T2 ", 1)
	writeGateDoc(t, repo, doc, all)
	file, _ := planGateFile(repo)
	st, _ := loadPlanGate(file)
	a := st[realPath(doc)]
	a.Fingerprint, a.Core = coreFingerprint([]byte(all)), ""
	st[realPath(doc)] = a
	savePlanGate(file, "test", st)
	if got := refused(t, repo); got != "" {
		t.Errorf("legacy finished plan refused: %q", got)
	}
	if got := docState(t, repo, doc); got.Core == "" || got.Fingerprint != planFingerprint([]byte(all)) || !got.Approved {
		t.Errorf("not upgraded: %+v", got)
	}
}

// Legacy skipped plan with cuts stays skipped.
func TestVLegacySkipAdopted(t *testing.T) {
	repo, doc := gateRepo(t, "")
	writeGateDoc(t, repo, doc, substackGateDoc(false))
	userSays(t, repo, skipWords)
	src := substackGateDoc(false)
	file, _ := planGateFile(repo)
	st, _ := loadPlanGate(file)
	a := st[realPath(doc)]
	a.Fingerprint, a.Skip, a.Core = coreFingerprint([]byte(src)), coreFingerprint([]byte(src)), ""
	st[realPath(doc)] = a
	savePlanGate(file, "test", st)
	if got := refused(t, repo); got != "" {
		t.Errorf("legacy skip refused: %q", got)
	}
	writeGateDoc(t, repo, doc, withPublish(src, "end"))
	if got := refused(t, repo); got == "" {
		t.Error("publish change after adopted skip passed")
	}
}

// Seeded linked worktree copy whose publish differs from the approved plan.
func TestVSeededCopyWithDifferentPublishWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	commitGateDoc(t, repo)
	userSays(t, repo, "si, stacked")
	writeGateDoc(t, repo, doc, substackGateDoc(false, approval(2, "si, stacked")))
	gitIn(t, repo, "commit", "-q", "-am", "docs: approval")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	if got := refused(t, wt); got != "" {
		t.Fatalf("unchanged copy: %q", got)
	}
	wdoc := filepath.Join(wt, ".bushi", "tasks", "x.md")
	src, _ := os.ReadFile(wdoc)
	os.WriteFile(wdoc, []byte(strings.Replace(string(src), "substacks: 1\n", "substacks: none\n", 1)), 0o644)
	if got := refused(t, wt); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("copy with substacks none: %q", got)
	}
}

// Fresh seeded copy (never recorded) differing only in publish, main doc approved with cuts.
func TestVFreshSeededCopyDifferingInPublishWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	writeGateDoc(t, repo, doc, substackGateDoc(false, approval(2, "si, stacked")))
	wsrc, _ := os.ReadFile(doc)
	gitIn(t, repo, "add", "-f", ".bushi/tasks/x.md")
	gitIn(t, repo, "commit", "-q", "-m", "docs: task")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	wdoc := filepath.Join(wt, ".bushi", "tasks", "x.md")
	os.WriteFile(wdoc, []byte(withPublish(string(wsrc), "end")), 0o644)
	if got := refused(t, wt); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("fresh copy with publish end: %q", got)
	}
}

// Writer launch while a substack waits and publish was changed by Bash.
func TestVWriterLaunchRefusedAfterBashPublishChange(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	writeGateDocRaw(t, repo, doc, withPublish(substackGateDoc(true, lines...), "slice"))
	if got := launchDecision(t, repo, "bushi-writer", writerPrompt); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("launch: %q", got)
	}
}
