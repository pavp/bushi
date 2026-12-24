package claude

import (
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
	if got := vCommitRefusal(t, repo); !strings.Contains(got, "substack 1-1 in ") {
		t.Errorf("commit: %q", got)
	}
}

// Same change written by Bash (no PostToolUse): gate settles on its own.
func TestVPublishEndByBashWhileSubstackWaitsRefuses(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	writeGateDocRaw(t, repo, doc, strings.Replace(substackGateDoc(true, lines...), "substacks: 1\n", "substacks: none\n", 1))
	if got := refused(t, repo); !strings.Contains(got, "substack 1-1 in ") {
		t.Errorf("edit: %q", got)
	}
	if got := vCommitRefusal(t, repo); !strings.Contains(got, "substack 1-1 in ") {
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
}

// Writer launch while a substack waits and publish was changed by Bash.
func TestVWriterLaunchRefusedAfterBashPublishChange(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	writeGateDocRaw(t, repo, doc, withPublish(substackGateDoc(true, lines...), "slice"))
	if got := launchDecision(t, repo, "bushi-writer", writerPrompt); !strings.Contains(got, "substack 1-1 in ") {
		t.Errorf("launch: %q", got)
	}
}
