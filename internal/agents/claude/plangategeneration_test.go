package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// stampGeneration rewrites every entry of the gate state with generation g, as a later bushi would leave it.
func stampGeneration(t *testing.T, repo string, g int) []byte {
	t.Helper()
	file, _ := planGateFile(repo)
	st := gateState(t, repo)
	for doc, a := range st {
		a.Generation = g
		st[doc] = a
	}
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestEverySaveStampsTheGateGeneration(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	for d, a := range gateState(t, repo) {
		if a.Generation != gateGeneration {
			t.Errorf("%s: generation %d, want %d", d, a.Generation, gateGeneration)
		}
	}
}

func TestABushiThatMeetsALaterGenerationNeverWritesTheState(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	approved := withLog("stacked", approval(2, "si, stacked"))
	want := stampGeneration(t, repo, gateGeneration+1)
	file, _ := planGateFile(repo)
	src := filepath.Join(repo, "a.go")

	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Errorf("an approved plan whose fingerprint matches was refused: %q", got)
	}

	writeGateDoc(t, repo, doc, strings.Replace(approved, "  - 1 one T1\n  - 2 two T2\n", "  - 1 one T1,T2\n", 1))
	userSays(t, repo, "si, stacked")
	if got := editRefusal(t, repo, "Edit", src); !strings.Contains(got, "written by a newer bushi") || !strings.Contains(got, "upgrade bushi") {
		t.Errorf("a changed plan under a newer state: %q", got)
	}
	if got, _ := os.ReadFile(file); !bytes.Equal(got, want) {
		t.Errorf("the newer state was rewritten:\n%s\nwant\n%s", got, want)
	}
	if l := journal(t, repo); !strings.Contains(l[len(l)-1], "written by a newer bushi") {
		t.Errorf("the journal does not say the state was left alone: %q", l)
	}

	writeGateDoc(t, repo, doc, approved)
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Errorf("the plan back as approved was refused: %q", got)
	}
}

// The fingerprint formula is part of the state an older bushi reads: when it changes, an older bushi takes
// every approved plan for a changed one and rewrites the state.
func TestThePlanFingerprintFormulaIsPinned(t *testing.T) {
	src := []byte(strings.Replace(strings.Replace(gateDoc, "DELIVERY", "stacked", 1), "BASE", "abc1234", 1))
	for name, got := range map[string]string{"plan": planFingerprint(src), "core": coreFingerprint(src)} {
		if want := pinnedFingerprints[name]; got != want {
			t.Errorf("the %s fingerprint changed (%s, was %s): raise the generation (gateGeneration in plangate.go) and pin the new value", name, got, want)
		}
	}
}

var pinnedFingerprints = map[string]string{
	"plan": "7875e4c35f89ac9aa421580ac7e54390a00fe339f9c62ad4af9c4d7c5e458ea1",
	"core": "7875e4c35f89ac9aa421580ac7e54390a00fe339f9c62ad4af9c4d7c5e458ea1",
}

func TestThePublishingFingerprintIsPinned(t *testing.T) {
	src := []byte(strings.NewReplacer("DELIVERY", "stacked", "BASE", "abc1234", "slices:\n", "substacks: 1\nslices:\n").Replace(gateDoc))
	if got, want := planFingerprint(src), "eb3593cc609af30fe7705af7b6c747a73a9336cf1aa5d1d15852e1b5ab86a77e"; got != want {
		t.Errorf("the publishing fingerprint changed (%s, was %s): raise the generation (gateGeneration in plangate.go) and pin the new value", got, want)
	}
}

func TestANewPlanUnderALaterGenerationIsRefused(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	want := stampGeneration(t, repo, gateGeneration+1)
	if out, err := exec.Command("git", "-C", repo, "switch", "-qc", "feat/y", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	y := filepath.Join(repo, ".bushi", "tasks", "y.md")
	writeGateDoc(t, repo, y, strings.NewReplacer("task: x", "task: y", "branch: feat/x", "branch: feat/y", "DELIVERY", "").Replace(gateDoc))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "upgrade bushi") {
		t.Errorf("an unapproved plan the newer state does not hold: %q", got)
	}
	file, _ := planGateFile(repo)
	if got, _ := os.ReadFile(file); !bytes.Equal(got, want) {
		t.Errorf("the newer state was rewritten:\n%s", got)
	}
}

func TestADeliveryChangeUnderALaterGenerationAsksForAnUpgrade(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	stampGeneration(t, repo, gateGeneration+1)
	writeGateDoc(t, repo, doc, withLog("chain", approval(2, "si, stacked")))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "upgrade bushi") {
		t.Errorf("a delivery this bushi cannot record: %q", got)
	}
}

func TestAnAnsweredSubstackUnderALaterGenerationAsksForAnUpgrade(t *testing.T) {
	repo, doc := gateRepo(t, "")
	src := strings.NewReplacer("slices:\n", "substacks: 1\nslices:\n", "- [ ] T1", "- [x] T1").Replace(withLog("stacked", approval(2, "si, stacked")))
	userSays(t, repo, "si, stacked")
	writeGateDoc(t, repo, doc, src)
	want := stampGeneration(t, repo, gateGeneration+1)
	userSays(t, repo, "later")
	writeGateDoc(t, repo, doc, src+"- L3 2026-12-02 approval: substack 1-1: \"later\"\n")
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "upgrade bushi") {
		t.Errorf("a substack answer this bushi cannot record: %q", got)
	}
	file, _ := planGateFile(repo)
	if got, _ := os.ReadFile(file); !bytes.Equal(got, want) {
		t.Errorf("the newer state was rewritten:\n%s", got)
	}
}

func TestANewPlanWrittenWithoutAnEditUnderALaterGenerationIsRefused(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	stampGeneration(t, repo, gateGeneration+1)
	if out, err := exec.Command("git", "-C", repo, "switch", "-qc", "feat/y", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	y := filepath.Join(repo, ".bushi", "tasks", "y.md")
	src := strings.NewReplacer("task: x", "task: y", "branch: feat/x", "branch: feat/y", "DELIVERY", "", "BASE", shortRef(t, repo, "main")).Replace(gateDoc)
	if err := os.WriteFile(y, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "upgrade bushi") {
		t.Errorf("an unapproved plan written without an Edit: %q", got)
	}
}
