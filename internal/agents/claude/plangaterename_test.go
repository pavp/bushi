package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

func renameSlice(src string) string {
	return strings.Replace(src, "  - 2 two T2\n", "  - 2 second T2\n", 1)
}

func TestRenamingASliceKeepsTheApproval(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	writeGateDoc(t, repo, doc, renameSlice(withLog("stacked", approval(2, "si, stacked"))))
	if a := docState(t, repo, doc); !a.Approved {
		t.Errorf("a renamed slice reset the approval: %+v", a)
	}
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("edit refused after a rename: %q", got)
	}
	if got := launchDecision(t, repo, "bushi-writer", writerPrompt); strings.Contains(got, "changed since the user approved it") {
		t.Errorf("writer launch refused after a rename: %q", got)
	}
}

func TestMovingTasksBetweenSlicesStillNeedsANewApproval(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	moved := strings.Replace(withLog("stacked", approval(2, "si, stacked")), "  - 1 one T1\n  - 2 two T2\n", "  - 1 one T2\n  - 2 two T1\n", 1)
	writeGateDoc(t, repo, doc, moved)
	if a := docState(t, repo, doc); a.Approved {
		t.Errorf("tasks moved between slices kept the approval: %+v", a)
	}
	refusedAsChanged(t, repo, "tasks moved between slices")
}

// saveLegacyState replaces doc's gate state with fingerprints an earlier Bushi wrote for src.
func saveLegacyState(t *testing.T, repo, doc, fp, core string) {
	t.Helper()
	file, _ := planGateFile(repo)
	st, err := loadPlanGate(file)
	if err != nil {
		t.Fatal(err)
	}
	a := st[realPath(doc)]
	a.Fingerprint, a.Core = fp, core
	st[realPath(doc)] = a
	if err := savePlanGate(file, "test", st); err != nil {
		t.Fatal(err)
	}
}

func TestAStateHashedWithSliceNamesIsAdopted(t *testing.T) {
	for name, core := range map[string]bool{"with core": true, "before publishing was hashed": false} {
		t.Run(name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			approve(t, repo, doc, "stacked", "si, stacked")
			src := withLog("stacked", approval(2, "si, stacked"))
			if core {
				saveLegacyState(t, repo, doc, fingerprint([]byte(src), true, true), fingerprint([]byte(src), false, true))
			} else {
				saveLegacyState(t, repo, doc, fingerprint([]byte(src), false, true), "")
			}
			writeGateDoc(t, repo, doc, src+"- L3 2026-12-02 note: after the upgrade\n")
			got := docState(t, repo, doc)
			if !got.Approved || got.Fingerprint != planFingerprint([]byte(src)) || got.Core != coreFingerprint([]byte(src)) {
				t.Errorf("state hashed with slice names not adopted: %+v", got)
			}
		})
	}
}

func TestAStateHashedWithSliceNamesForAnotherPlanIsNotAdopted(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	src := withLog("stacked", approval(2, "si, stacked"))
	grown := growPlan(src)
	saveLegacyState(t, repo, doc, fingerprint([]byte(grown), true, true), fingerprint([]byte(grown), false, true))
	writeGateDoc(t, repo, doc, src+"- L3 2026-12-02 note: after the upgrade\n")
	if got := docState(t, repo, doc); got.Approved {
		t.Errorf("a state hashed for another plan was adopted: %+v", got)
	}
}
