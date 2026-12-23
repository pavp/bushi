package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// checkPlanRuns fails when an edit, a writer launch or a commit is refused in repo.
func checkPlanRuns(t *testing.T, repo, when string) {
	t.Helper()
	if got := refused(t, repo); got != "" {
		t.Errorf("%s: edit refused: %q", when, got)
	}
	if got := launchDecision(t, repo, "bushi-writer", writerPrompt); got != "" {
		t.Errorf("%s: launch refused: %q", when, got)
	}
	if got := vCommitRefusal(t, repo); got != "" {
		t.Errorf("%s: commit refused: %q", when, got)
	}
}

func TestAnyReplyReleasesAWaitingPlan(t *testing.T) {
	for _, reply := range []string{"ok", "why two slices?"} {
		t.Run(reply, func(t *testing.T) {
			repo, _ := gateRepo(t, "")
			if got := refused(t, repo); !strings.Contains(got, "any reply they type releases it") || strings.Contains(got, "word for word") {
				t.Errorf("before the reply: %q", got)
			}
			userSays(t, repo, reply)
			checkPlanRuns(t, repo, "after the reply")
		})
	}
}

func TestAReleasedPlanNeverWaitsAgain(t *testing.T) {
	plan := withLog("stacked")
	for name, changed := range map[string]string{
		"a new task":         addTask3(plan),
		"moved tasks":        strings.Replace(plan, "  - 2 two T2\n", "  - 2 two T1,T2\n", 1),
		"one slice":          strings.Replace(plan, "  - 1 one T1\n  - 2 two T2\n", "  - 1 one T1,T2\n", 1),
		"another publish":    withPublish(plan, "slice"),
		"another delivery":   withLog("chain"),
		"no delivery":        withLog(""),
		"an unreadable task": strings.Replace(plan, "- [ ] T1 S1 one: a.", "- [x] T1 S1 one (abc1234): a.", 1),
	} {
		for _, reply := range []string{"ok", skipWords} {
			t.Run(name+" after "+reply, func(t *testing.T) {
				repo, doc := gateRepo(t, "stacked")
				userSays(t, repo, reply)
				writeGateDoc(t, repo, doc, changed)
				checkPlanRuns(t, repo, "after the change")
				if got := stopNotice(t, repo, "s1"); strings.Contains(got.SystemMessage, wantPlanNotice) {
					t.Errorf("Stop says the plan waits: %+v", got)
				}
			})
		}
	}
}

func TestAReleasedPlanWhoseSlicesLeaveAndReturnDoesNotWait(t *testing.T) {
	for _, reply := range []string{"ok", skipWords} {
		repo, doc := gateRepo(t, "")
		userSays(t, repo, reply)
		writeGateDoc(t, repo, doc, strings.Replace(withLog(""), "  - 1 one T1\n  - 2 two T2\n", "", 1))
		writeGateDoc(t, repo, doc, addTask3(withLog("")))
		if got := refused(t, repo); got != "" {
			t.Errorf("after %q: %q", reply, got)
		}
	}
}

func TestAStateOfAnOlderBushiKeepsItsReleases(t *testing.T) {
	const old = "7875e4c35f89ac9aa421580ac7e54390a00fe339f9c62ad4af9c4d7c5e458ea1"
	for name, c := range map[string]struct {
		entry string
		waits bool
	}{
		"approved":                     {`{"fingerprint":"FP","core":"FP","approved":true,"delivery":"stacked","accepted":"FP","generation":1}`, false},
		"changed since its approval":   {`{"fingerprint":"FP","core":"FP","approved":false,"delivery":"stacked","accepted":"other","mark":1,"generation":1}`, false},
		"revoked without a delivery":   {`{"fingerprint":"FP","core":"FP","approved":false,"accepted":"other","mark":1,"generation":1}`, false},
		"skipped":                      {`{"fingerprint":"FP","core":"FP","approved":false,"skip":"FP","generation":1}`, false},
		"never approved, one reply in": {`{"fingerprint":"FP","core":"FP","approved":false,"prompts":["hello"],"mark":1,"seen":1,"generation":1}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			repo, doc := gateRepo(t, "stacked")
			file, _ := planGateFile(repo)
			key, _ := json.Marshal(realPath(doc))
			if err := os.WriteFile(file, []byte("{"+string(key)+":"+strings.ReplaceAll(c.entry, "FP", old)+"}"), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := refused(t, repo); c.waits != (got != "") {
				t.Errorf("as written: %q", got)
			}
			if !c.waits {
				writeGateDoc(t, repo, doc, addTask3(withLog("stacked")))
				checkPlanRuns(t, repo, "after a change")
			}
		})
	}
}

// planOn switches repo to a new branch cut from main and has session write its task document there.
func planOn(t *testing.T, repo, branch, session string) string {
	t.Helper()
	gitIn(t, repo, "switch", "-q", "-c", branch, "main")
	doc := filepath.Join(repo, ".bushi", "tasks", filepath.Base(branch)+".md")
	src := strings.Replace(withLog(""), "branch: feat/x", "branch: "+branch, 1)
	writeGateDocRaw(t, repo, doc, strings.Replace(src, "task: x", "task: "+filepath.Base(branch), 1))
	raw, _ := json.Marshal(map[string]any{"cwd": repo, "session_id": session, "tool_name": "Write", "tool_input": map[string]any{"file_path": doc}})
	if err := PostToolUse(bytes.NewReader(raw), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestAReplyReleasesEveryPlanTheSessionWrote(t *testing.T) {
	for _, reply := range []string{"ok, both", skipWords, releaseWords} {
		t.Run(reply, func(t *testing.T) {
			repo, _ := gateRepo(t, "")
			planOn(t, repo, "feat/y", "s1")
			planOn(t, repo, "feat/other", "s2")
			gitIn(t, repo, "switch", "-q", "main")
			userSays(t, repo, reply)
			for branch, waits := range map[string]bool{"feat/x": false, "feat/y": false, "feat/other": true} {
				gitIn(t, repo, "switch", "-q", branch)
				if got := refused(t, repo); waits != strings.Contains(got, "waits for the user's approval") {
					t.Errorf("%s: %q", branch, got)
				}
			}
		})
	}
}

func TestAReplyReleasesThePlanOfTheBranchWhoeverWroteIt(t *testing.T) {
	repo, _ := gateRepo(t, "")
	planOn(t, repo, "feat/other", "s2")
	userSays(t, repo, "ok")
	if got := refused(t, repo); got != "" {
		t.Errorf("after the reply: %q", got)
	}
}

func TestAShellCommandTakesOnlyAPlanItChanged(t *testing.T) {
	for name, c := range map[string]struct {
		change func(string) string
		waits  bool
	}{
		"untouched": {func(s string) string { return s }, true},
		"changed":   {growPlan, false},
	} {
		t.Run(name, func(t *testing.T) {
			repo, _ := gateRepo(t, "")
			doc := planOn(t, repo, "feat/other", "s2")
			bashWrite(t, repo, doc, c.change(string(mustRead(t, doc))), "make")
			gitIn(t, repo, "switch", "-q", "main")
			userSays(t, repo, "ok")
			gitIn(t, repo, "switch", "-q", "feat/other")
			if got := refused(t, repo); c.waits != (got != "") {
				t.Errorf("refusal %q", got)
			}
		})
	}
}

func TestAStateWithoutASessionWaitsForAReplyOnItsBranch(t *testing.T) {
	repo, _ := gateRepo(t, "")
	file, _ := planGateFile(repo)
	st := gateState(t, repo)
	for doc, a := range st {
		a.Session = ""
		st[doc] = a
	}
	if err := savePlanGate(file, "test", st); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "switch", "-q", "main")
	userSays(t, repo, "ok")
	gitIn(t, repo, "switch", "-q", "feat/x")
	if got := refused(t, repo); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("after a reply on another branch: %q", got)
	}
	userSays(t, repo, "ok")
	checkPlanRuns(t, repo, "after a reply on its branch")
}

func TestAnotherPlanInAReleasedPlansPlaceWaits(t *testing.T) {
	other := strings.Replace(addTask3(withLog("")), "branch: feat/x\n", "branch: feat/new\n", 1)
	for _, reply := range []string{"ok", skipWords} {
		for name, replace := range map[string]func(t *testing.T, repo, doc string){
			"same path": func(t *testing.T, repo, doc string) { writeGateDoc(t, repo, doc, other) },
			"same task": func(t *testing.T, repo, doc string) {
				writeGateDoc(t, repo, filepath.Join(filepath.Dir(doc), "t2.md"), other)
			},
		} {
			t.Run(name+" after "+reply, func(t *testing.T) {
				repo, doc := gateRepo(t, "")
				userSays(t, repo, reply)
				gitIn(t, repo, "checkout", "-q", "-b", "feat/new", "main")
				replace(t, repo, doc)
				if got := refused(t, repo); !strings.Contains(got, "waits for the user's approval") {
					t.Errorf("edit: %q", got)
				}
			})
		}
	}
}

func TestAReleasedPlanWhoseBranchIsRenamedStaysReleased(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "ok")
	writeGateDoc(t, repo, doc, strings.Replace(withLog(""), "branch: feat/x\n", "branch: feat/y\n", 1))
	checkPlanRuns(t, repo, "after the rename")
}
