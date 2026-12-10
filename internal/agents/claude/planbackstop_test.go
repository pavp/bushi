package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	skipPhrase   = "bushi skip plan"
	writerPrompt = "Spec: .bushi/tasks/x.md, T1, S1. Read it until ## Log.\n\n## Edit surfaces\na.go\n"
	commitA      = `echo "Risk: none" && git commit -m "feat: a"`
)

func TestAWriterLaunchWaitsWithThePlan(t *testing.T) {
	repo, doc := gateRepo(t, "")
	got := launchDecision(t, repo, "bushi-writer", writerPrompt)
	if !strings.Contains(got, "waits for the user's approval") || !strings.Contains(got, "then launch again") || !strings.Contains(got, skipPhrase) {
		t.Errorf("writer launch while the plan waits: %q", got)
	}
	for _, agent := range []string{"bushi-verifier", "bushi-explorer", "general-purpose"} {
		if got := launchDecision(t, repo, agent, "map the module"); got != "" {
			t.Errorf("%s launch while the plan waits: %q", agent, got)
		}
	}
	approve(t, repo, doc, "stacked", "si, stacked")
	if got := launchDecision(t, repo, "bushi-writer", writerPrompt); got != "" {
		t.Errorf("writer launch after the approval: %q", got)
	}
}

func TestACommitWaitsWithThePlanButTaskDocumentsMayBeCommitted(t *testing.T) {
	repo, doc := gateRepo(t, "")
	stage(t, repo, "a.go", "package a\n")
	if got := runPreToolUseBash(t, repo, commitA, ""); !strings.Contains(got, "waits for the user's approval") || !strings.Contains(got, "then commit again") || !strings.Contains(got, skipPhrase) {
		t.Errorf("commit while the plan waits: %q", got)
	}
	if got := runPreToolUseBash(t, repo, commitA, "bushi-writer"); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("a writer's commit while the plan waits: %q", got)
	}
	gitIn(t, repo, "reset", "-q", "a.go")
	gitIn(t, repo, "add", "-f", doc)
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "docs: plan"`, ""); got != "" {
		t.Errorf("a commit of the task document alone: %q", got)
	}
	gitIn(t, repo, "add", "a.go")
	approve(t, repo, doc, "stacked", "si, stacked")
	if got := runPreToolUseBash(t, repo, commitA, ""); got != "" {
		t.Errorf("commit after the approval: %q", got)
	}
}

func TestACommitOnABranchWithoutARecordedPlanStillPasses(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	withBushiConfig(t)
	putDoc(t, repo, "demo", hookDoc)
	stage(t, repo, "a.go", "package a\n")
	if got := runPreToolUseBash(t, repo, commitA, ""); got != "" {
		t.Errorf("commit without a recorded plan: %q", got)
	}
}

func TestBushiSkipPlanLetsThePlanThroughUntilItChanges(t *testing.T) {
	repo, doc := gateRepo(t, "")
	src := filepath.Join(repo, "a.go")
	for _, c := range []struct {
		prompt string
		extra  map[string]any
	}{
		{skipPhrase, map[string]any{"agent_id": "a1"}},
		{"<task-notification>" + skipPhrase, nil},
		{skipPhrase + " please", nil},
		{"please " + skipPhrase, nil},
	} {
		promptFrom(t, repo, c.prompt, c.extra)
		if got := refused(t, repo); got == "" {
			t.Errorf("%q with %v let the plan through", c.prompt, c.extra)
		}
	}
	userSays(t, repo, "  Bushi  Skip Plan ")
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Errorf("edit after the skip phrase: %q", got)
	}
	if got := launchDecision(t, repo, "bushi-writer", writerPrompt); got != "" {
		t.Errorf("writer launch after the skip phrase: %q", got)
	}
	stage(t, repo, "a.go", "package a\n")
	if got := runPreToolUseBash(t, repo, commitA, ""); got != "" {
		t.Errorf("commit after the skip phrase: %q", got)
	}
	writeGateDoc(t, repo, doc, withLog("", "- L2 2026-12-02 note: working"))
	if got := refused(t, repo); got != "" {
		t.Errorf("a Log entry ended the skip: %q", got)
	}
	writeGateDoc(t, repo, doc, addTask3(withLog("")))
	if got := refused(t, repo); !strings.Contains(got, "waits for the user's approval") || !strings.Contains(got, skipPhrase) {
		t.Errorf("after the plan changed: %q", got)
	}
}

// optOutOfThePlanGate writes the config --no-plan-gate leaves behind.
func optOutOfThePlanGate(t *testing.T) {
	t.Helper()
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if err := os.MkdirAll(filepath.Join(dir, "bushi"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bushi", "config.json"), []byte(`{"schema": 4, "optOuts": ["plan-gate"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheBackstopsFollowThePlanGateOptOut(t *testing.T) {
	repo, _ := gateRepo(t, "")
	stage(t, repo, "a.go", "package a\n")
	optOutOfThePlanGate(t)
	if got := launchDecision(t, repo, "bushi-writer", writerPrompt); got != "" {
		t.Errorf("writer launch with the plan gate opted out: %q", got)
	}
	if got := runPreToolUseBash(t, repo, commitA, ""); got != "" {
		t.Errorf("commit with the plan gate opted out: %q", got)
	}
	if got := refused(t, repo); got != "" {
		t.Errorf("edit with the plan gate opted out: %q", got)
	}
}

func TestBackstopsFailOpenOnACorruptGateState(t *testing.T) {
	repo, _ := gateRepo(t, "")
	common, err := exec.Command("git", "-C", repo, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(strings.TrimSpace(string(common)), "bushi", "plan-gate.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "a.go", "package a\n")
	if got := runPreToolUseBash(t, repo, commitA, ""); got != "" {
		t.Errorf("commit with a corrupt gate state: %q", got)
	}
	if got := launchDecision(t, repo, "bushi-writer", writerPrompt); got != "" {
		t.Errorf("writer launch with a corrupt gate state: %q", got)
	}
}

func TestAWaitingPlanRefusesCommitVariants(t *testing.T) {
	repo, _ := gateRepo(t, "")
	stage(t, repo, "a.go", "package a\n")
	elsewhere := t.TempDir()
	for _, c := range []struct{ cwd, command string }{
		{repo, `echo "Risk: none" && git -c core.editor=true commit -m "feat: a"`},
		{repo, "env FOO=1 " + commitA},
		{elsewhere, "git -C '" + repo + "'" + ` commit -m "feat: a"; echo "Risk: none"`},
		{repo, "git commit --amend --no-edit"},
	} {
		if got := runPreToolUseBash(t, c.cwd, c.command, ""); !strings.Contains(got, "then commit again") {
			t.Errorf("%q from %s while the plan waits: %q", c.command, c.cwd, got)
		}
	}
}

func TestAWriterLaunchOnAnUnplannedBranchPasses(t *testing.T) {
	repo, _ := gateRepo(t, "")
	// A branch cut from main within chainWindow of leaving feat/x inherits its plan, so main is entered hours earlier.
	cmd := exec.Command("git", "-C", repo, "switch", "-q", "main")
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE=@"+strconv.FormatInt(time.Now().Add(-5*time.Hour).Unix(), 10)+" +0000")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	gitIn(t, repo, "switch", "-q", "-c", "hotfix/y")
	if got := launchDecision(t, repo, "bushi-writer", writerPrompt); got != "" {
		t.Errorf("writer launch on hotfix/y: %q", got)
	}
	stage(t, repo, "a.go", "package a\n")
	if got := runPreToolUseBash(t, repo, commitA, ""); got != "" {
		t.Errorf("commit on hotfix/y: %q", got)
	}
}
