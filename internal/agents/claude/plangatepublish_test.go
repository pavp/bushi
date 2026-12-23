package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

// withPublish sets publish in a gate document.
func withPublish(src, value string) string {
	return strings.Replace(src, "slices:\n", "publish: "+value+"\nslices:\n", 1)
}

func TestAPlanChangedToPublishAtTheEndWaitsOnNoSubstack(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	writeGateDoc(t, repo, doc, substackGateDoc(false))
	writeGateDoc(t, repo, doc, withPublish(substackGateDoc(true), "end"))
	if sub, waits := substackWaits(docState(t, repo, doc)); waits {
		t.Errorf("publish: end waits on %v", sub)
	}
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("edit refused: %q", got)
	}
}

func TestRevertingPublishRestoresTheApprovedPlan(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	writeGateDoc(t, repo, doc, withPublish(substackGateDoc(true, lines...), "end"))
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, "- L4 2026-12-02 note: publish reverted")...))
	if a := docState(t, repo, doc); !a.Approved {
		t.Errorf("reverted publish is not approved: %+v", a)
	}
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); strings.Contains(got, "waits for the user's approval") {
		t.Errorf("reverted publish still refused as changed: %q", got)
	}
}

func TestPlanApprovedBeforeTheUpgradeStaysApproved(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	src := substackGateDoc(true, lines...)
	file, _ := planGateFile(repo)
	st, err := loadPlanGate(file)
	if err != nil {
		t.Fatal(err)
	}
	a := st[realPath(doc)]
	a.Fingerprint, a.Core = coreFingerprint([]byte(src)), ""
	st[realPath(doc)] = a
	if err := savePlanGate(file, "test", st); err != nil {
		t.Fatal(err)
	}
	writeGateDoc(t, repo, doc, src+"- L4 2026-12-02 note: after the upgrade\n")
	got := docState(t, repo, doc)
	if !got.Approved || got.Core != coreFingerprint([]byte(src)) || got.Fingerprint != planFingerprint([]byte(src)) {
		t.Errorf("legacy approval not adopted: %+v", got)
	}
	if _, waits := substackWaits(got); !waits {
		t.Error("the finished substack no longer waits after adoption")
	}
}

func TestPlanFingerprintHashesEffectiveValues(t *testing.T) {
	plain := withLog("stacked")
	if planFingerprint([]byte(plain)) != coreFingerprint([]byte(plain)) {
		t.Error("a plan without cuts and publish end changed its fingerprint")
	}
	if planFingerprint([]byte(withPublish(plain, "end"))) != planFingerprint([]byte(plain)) {
		t.Error("publish: end differs from an empty publish without cuts")
	}
	if planFingerprint([]byte(strings.Replace(plain, "slices:\n", "substacks: none\nslices:\n", 1))) != planFingerprint([]byte(plain)) {
		t.Error("substacks: none differs from no substacks")
	}
	cut := substackGateDoc(false)
	if planFingerprint([]byte(withPublish(cut, "substack"))) != planFingerprint([]byte(cut)) {
		t.Error("publish: substack differs from an empty publish with cuts")
	}
	if planFingerprint([]byte(cut)) == planFingerprint([]byte(plain)) {
		t.Error("the cuts are not hashed")
	}
}

func TestCutsWrittenWithTheApprovalStillApproveThePlan(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	writeGateDoc(t, repo, doc, substackGateDoc(false, approval(2, "si, stacked")))
	if a := docState(t, repo, doc); !a.Approved {
		t.Errorf("cuts written with the approval entry: %+v", a)
	}
}

func TestAPublishAndTaskChangeRevertedIsApprovedAgain(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	approved := withLog("stacked", approval(2, "si, stacked"))
	writeGateDoc(t, repo, doc, withPublish(approved, "slice"))
	writeGateDoc(t, repo, doc, addTask3(withPublish(approved, "slice")))
	writeGateDoc(t, repo, doc, approved)
	if got := refused(t, repo); got != "" {
		t.Errorf("reverted after a publish and a task change: %q", got)
	}
}

func TestANeverApprovedPlanWithAPublishToggleStaysRefused(t *testing.T) {
	repo, doc := gateRepo(t, "")
	src := withLog("stacked")
	writeGateDoc(t, repo, doc, src)
	writeGateDoc(t, repo, doc, withPublish(src, "slice"))
	writeGateDoc(t, repo, doc, src)
	if got := refused(t, repo); got == "" {
		t.Error("a plan the user never approved passed")
	}
	if a := docState(t, repo, doc); a.Approved || a.Accepted != "" {
		t.Errorf("state %+v", a)
	}
}

func TestASkippedPlanWithAPublishToggleIsNotApproved(t *testing.T) {
	repo, doc := gateRepo(t, "stacked")
	userSays(t, repo, skipWords)
	src := withLog("stacked")
	writeGateDoc(t, repo, doc, withPublish(src, "slice"))
	writeGateDoc(t, repo, doc, src)
	if a := docState(t, repo, doc); a.Approved || a.Accepted != "" {
		t.Errorf("skip became an approval: %+v", a)
	}
}

func TestChangingPublishOrSubstacksWhileASubstackWaitsKeepsItsQuestion(t *testing.T) {
	for name, change := range map[string]func(string) string{
		"publish end":    func(s string) string { return withPublish(s, "end") },
		"publish slice":  func(s string) string { return withPublish(s, "slice") },
		"substacks none": func(s string) string { return strings.Replace(s, "substacks: 1\n", "substacks: none\n", 1) },
		"no substacks":   func(s string) string { return strings.Replace(s, "substacks: 1\n", "", 1) },
	} {
		t.Run(name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			lines := finishSubstack(t, repo, doc)
			writeGateDoc(t, repo, doc, change(substackGateDoc(true, lines...)))
			if got := refused(t, repo); !strings.Contains(got, "substack 1-1 in ") {
				t.Errorf("edit: %q", got)
			}
			userSays(t, repo, "deliver it later")
			writeGateDoc(t, repo, doc, change(substackGateDoc(true, append(lines, "- L4 2026-12-05 approval: substack 1-1: \"deliver it later\"")...)))
			checkPlanRuns(t, repo, "after the answer")
		})
	}
}
