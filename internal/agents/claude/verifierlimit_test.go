package claude

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const verifierLaunch = "Verify .bushi/tasks/demo.md from the baseline commit; run go test ./..."

func blockedReport(blocker string) string {
	return blocker + "\nS2: met\n\nVerdict: blocked"
}

// verifierNotice runs Stop with the Risk line check off and returns its user-only message.
func verifierNotice(t *testing.T, repo string) hookOutput {
	t.Helper()
	dir, err := configDir()
	if err != nil {
		t.Fatal(err)
	}
	setLevel(t, dir, "off", ruleStopRisk)
	return runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done.\n\nRisk: none"})
}

func userPrompt(t *testing.T, repo string) {
	t.Helper()
	runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1", "cwd": repo, "prompt": "go on"})
}

// ageVerdicts moves every recorded verdict an hour back, so a prompt submitted now is newer than all of them
// although the prompt counter keeps whole seconds.
func ageVerdicts(t *testing.T, repo string) {
	t.Helper()
	file, ok := verifierFile(repo)
	if !ok {
		t.Fatal("no verifier file")
	}
	st := loadVerifier(file)
	for i := range st.Verdicts {
		st.Verdicts[i].At = st.Verdicts[i].At.Add(-time.Hour)
	}
	saveVerifier(file, st)
}

func ledgerRules(t *testing.T, config string) string {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(config, "bushi", "denials.log"))
	return string(data)
}

func TestSixthBlockedRecheckGoesToTheUser(t *testing.T) {
	config := withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "a.go", "package x\n", "feat: add a\n\nRisk: none")
	verifierReported(t, repo, "agent_1", blockedReport("S1: unmet: TestA fails"))
	if got := verifierNotice(t, repo); got.SystemMessage != "" {
		t.Fatalf("one blocked verdict told the user: %q", got.SystemMessage)
	}
	commitFile(t, repo, "a.go", "package x\n\n// fix\n", "fix: correct a\n\nRisk: none")
	verifierReported(t, repo, "agent_1", blockedReport("S1: unmet: TestA still fails"))
	got := verifierNotice(t, repo)
	if !strings.HasPrefix(got.SystemMessage, "bushi dev: ") || !strings.Contains(got.SystemMessage, "blocked 2 times in a row on feat/x") ||
		!strings.Contains(got.SystemMessage, "S1: unmet: TestA still fails") || strings.Contains(got.SystemMessage, "S2: met") || got.Decision != "" {
		t.Fatalf("second blocked verdict: %+v", got)
	}
	if got := verifierNotice(t, repo); got.SystemMessage != "" {
		t.Errorf("the same blocked verdict told the user twice: %q", got.SystemMessage)
	}
	if got := launchDecision(t, repo, "bushi-verifier", verifierLaunch); got != "" {
		t.Fatalf("the third launch was refused: %q", got)
	}
	commitFile(t, repo, "a.go", "package x\n\n// fix again\n", "fix: correct a again\n\nRisk: none")
	userPrompt(t, repo)
	verifierReported(t, repo, "agent_1", blockedReport("S1: unmet: TestA fails a third time"))
	if got := verifierNotice(t, repo); !strings.Contains(got.SystemMessage, "blocked 3 times in a row on feat/x") || !strings.Contains(got.SystemMessage, "TestA fails a third time") {
		t.Errorf("third blocked verdict: %q", got.SystemMessage)
	}
	verifierReported(t, repo, "agent_1", blockedReport("S1: unmet: a fourth time"))
	if got := verifierNotice(t, repo).SystemMessage; !strings.Contains(got, "rethinks the cause") || !strings.Contains(got, "6 in a row") {
		t.Errorf("fourth blocked verdict: %q", got)
	}
	if got := launchDecision(t, repo, "bushi-verifier", verifierLaunch); got != "" {
		t.Fatalf("a launch below the limit was refused: %q", got)
	}
	for range 2 {
		verifierReported(t, repo, "agent_1", blockedReport("S1: unmet: again"))
	}
	if got := verifierNotice(t, repo); !strings.Contains(got.SystemMessage, "waits for your reply") {
		t.Errorf("sixth blocked verdict: %q", got.SystemMessage)
	}
	got4 := launchDecision(t, repo, "bushi-verifier", verifierLaunch)
	if !strings.Contains(got4, "blocked 6 times in a row on feat/x") || !strings.Contains(got4, "ask the user") || !strings.Contains(got4, "after they answer") {
		t.Errorf("launch at the limit after a prompt older than the verdict: %q", got4)
	}
	if !strings.Contains(ledgerRules(t, config), `"rule":"verifier-recheck-limit"`) {
		t.Errorf("the refusal is not in the ledger: %s", ledgerRules(t, config))
	}
}

func TestTwoBlockedVerdictsReachTheUserWhenStopBlocks(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	verifierReported(t, repo, "agent_1", blockedReport("S1: unmet"))
	verifierReported(t, repo, "agent_2", blockedReport("S1: unmet: still"))
	threeHighRiskCommits(t, repo)
	got := verifierNotice(t, repo)
	if got.Decision != "block" || !strings.Contains(got.SystemMessage, "blocked 2 times in a row on feat/x") {
		t.Errorf("Stop blocked without the user message: %+v", got)
	}
}

func TestAnIncompleteReportIsNoBlockedVerdict(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "a.go", "package x\n", "feat: add a\n\nRisk: none")
	verifierReported(t, repo, "agent_1", blockedReport("S1: unmet"))
	verifierReported(t, repo, "agent_1", "S1: met, output:\n```\nVerdict: blocked\n```\nS2: unverified: needs the network\n\nVerdict: incomplete")
	if got := verifierNotice(t, repo).SystemMessage; got != "" {
		t.Errorf("an incomplete report counted as a blocked verdict: %q", got)
	}
	verifierReported(t, repo, "agent_1", blockedReport("S1: unmet: still\nS3: unverified: needs the network"))
	got := verifierNotice(t, repo).SystemMessage
	if !strings.Contains(got, "blocked 2 times in a row on feat/x") || !strings.Contains(got, "S1: unmet: still") {
		t.Errorf("the blocked verdict before the incomplete report no longer counts: %q", got)
	}
	if strings.Contains(got, "S3: unverified") {
		t.Errorf("an unverified item was named as a blocker: %q", got)
	}
}

func TestAPassBetweenBlockedVerdictsRestartsTheCount(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	verifierReported(t, repo, "agent_1", blockedReport("S1: unmet"))
	verifierReported(t, repo, "agent_2", "S1: met\n\nVerdict: pass")
	verifierReported(t, repo, "agent_3", blockedReport("S1: unmet"))
	if got := verifierNotice(t, repo); got.SystemMessage != "" {
		t.Errorf("blocked, pass, blocked told the user: %q", got.SystemMessage)
	}
	for _, id := range []string{"agent_4", "agent_5", "agent_6", "agent_7", "agent_8"} {
		verifierReported(t, repo, id, blockedReport("S1: unmet"))
	}
	ageVerdicts(t, repo)
	if got := launchDecision(t, repo, "bushi-verifier", verifierLaunch); !strings.Contains(got, "blocked 6 times in a row") {
		t.Errorf("six blocked verdicts after the pass, no prompt since: %q", got)
	}
}

func TestBlockedVerdictsOnAnotherBranchStaySilent(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/other")
	for _, id := range []string{"agent_1", "agent_2", "agent_3", "agent_4", "agent_5", "agent_6"} {
		verifierReported(t, repo, id, blockedReport("S1: unmet"))
	}
	gitIn(t, repo, "switch", "-q", "-c", "feat/x", "main")
	if got := verifierNotice(t, repo); got.SystemMessage != "" {
		t.Errorf("another branch's verdicts told the user: %q", got.SystemMessage)
	}
	if got := launchDecision(t, repo, "bushi-verifier", verifierLaunch); got != "" {
		t.Errorf("another branch's verdicts refused the launch: %q", got)
	}
}

func TestANewerPromptLetsALaunchPastTheLimitThrough(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, id := range []string{"agent_1", "agent_2", "agent_3", "agent_4", "agent_5", "agent_6"} {
		verifierReported(t, repo, id, blockedReport("S1: unmet"))
	}
	ageVerdicts(t, repo)
	if got := launchDecision(t, repo, "bushi-verifier", verifierLaunch); got == "" {
		t.Fatal("the launch past the limit ran before any prompt")
	}
	userPrompt(t, repo)
	if got := launchDecision(t, repo, "bushi-verifier", verifierLaunch); got != "" {
		t.Errorf("the launch past the limit after the user's answer was refused: %q", got)
	}
}

func TestVerdictsWithoutATimeLoadAsOld(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	file, ok := verifierFile(repo)
	if !ok {
		t.Fatal("no verifier file")
	}
	head := shortHead(t, repo)
	old := `{"passed":[],"verdicts":[`
	for i := range 6 {
		if i > 0 {
			old += ","
		}
		old += `{"head":"` + head + `","pass":false,"branch":"feat/x"}`
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(old+"]}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := verifierNotice(t, repo); got.SystemMessage != "" {
		t.Errorf("verdicts without a time told the user: %q", got.SystemMessage)
	}
	userPrompt(t, repo)
	if got := launchDecision(t, repo, "bushi-verifier", verifierLaunch); got != "" {
		t.Errorf("verdicts without a time refused a launch after a prompt: %q", got)
	}
}

func TestATaskNotificationTurnDoesNotLiftTheRecheckLimit(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, id := range []string{"agent_1", "agent_2", "agent_3", "agent_4", "agent_5", "agent_6"} {
		verifierReported(t, repo, id, blockedReport("S1: unmet"))
	}
	ageVerdicts(t, repo)
	for _, prompt := range []string{"<task-notification>agent finished</task-notification>", "  \n<system-reminder>x</system-reminder>"} {
		runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1", "cwd": repo, "prompt": prompt})
		if got := launchDecision(t, repo, "bushi-verifier", verifierLaunch); !strings.Contains(got, "blocked 6 times in a row") {
			t.Fatalf("a turn Claude Code started (%q) lifted the refusal: %q", prompt, got)
		}
	}
	userPrompt(t, repo)
	if got := launchDecision(t, repo, "bushi-verifier", verifierLaunch); got != "" {
		t.Errorf("the user's prompt after the notification did not lift the refusal: %q", got)
	}
}

func TestAnAgentSessionPromptLiftsTheRecheckLimit(t *testing.T) {
	config := withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, id := range []string{"agent_1", "agent_2", "agent_3", "agent_4", "agent_5", "agent_6"} {
		verifierReported(t, repo, id, blockedReport("S1: unmet"))
	}
	ageVerdicts(t, repo)
	runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1", "cwd": repo, "agent_type": "my-agent", "prompt": "go on"})
	if count, _, _ := Prompts(config, "s1"); count != 0 {
		t.Errorf("a claude --agent prompt was counted: %d", count)
	}
	if got := launchDecision(t, repo, "bushi-verifier", verifierLaunch); got != "" {
		t.Errorf("a prompt typed in a claude --agent session did not lift the refusal: %q", got)
	}
}

func TestASubagentPromptDoesNotLiftTheRecheckLimit(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, id := range []string{"agent_1", "agent_2", "agent_3", "agent_4", "agent_5", "agent_6"} {
		verifierReported(t, repo, id, blockedReport("S1: unmet"))
	}
	ageVerdicts(t, repo)
	runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1", "cwd": repo, "agent_type": "my-agent", "agent_id": "a1", "prompt": "go on"})
	if got := launchDecision(t, repo, "bushi-verifier", verifierLaunch); !strings.Contains(got, "blocked 6 times in a row") {
		t.Errorf("a subagent's prompt lifted the refusal: %q", got)
	}
}

// resumeDecision runs the launch guard on a message to an agent and returns its deny reason, or "" when it is sent.
func resumeDecision(t *testing.T, repo, to string) string {
	t.Helper()
	got := runHook(t, PreToolUseAgent, map[string]any{"session_id": "s1", "cwd": repo, "tool_name": "SendMessage", "tool_input": map[string]any{"to": to, "message": "Recheck the fix"}})
	if got.HookSpecificOutput == nil {
		return ""
	}
	return got.HookSpecificOutput.PermissionDecisionReason
}

func TestAResumedVerifierMeetsTheRecheckLimit(t *testing.T) {
	config := withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for range 5 {
		verifierReported(t, repo, "agent_1", blockedReport("S1: unmet"))
	}
	ageVerdicts(t, repo)
	if got := resumeDecision(t, repo, "agent_1"); got != "" {
		t.Fatalf("a recheck below the limit was refused: %q", got)
	}
	verifierReported(t, repo, "agent_1", blockedReport("S1: unmet"))
	ageVerdicts(t, repo)
	if got := resumeDecision(t, repo, "agent_1"); !strings.HasPrefix(got, "bushi dev: ") || !strings.Contains(got, "was not sent") || !strings.Contains(got, "blocked 6 times in a row on feat/x") || !strings.Contains(got, "ask the user") {
		t.Errorf("a resumed recheck at the limit: %q", got)
	}
	if !strings.Contains(ledgerRules(t, config), `"rule":"verifier-recheck-limit"`) {
		t.Errorf("the refusal is not in the ledger: %s", ledgerRules(t, config))
	}
	if got := resumeDecision(t, repo, "writer_1"); got != "" {
		t.Errorf("a message to another agent was refused: %q", got)
	}
	userPrompt(t, repo)
	if got := resumeDecision(t, repo, "agent_1"); got != "" {
		t.Errorf("the recheck after the user's answer was refused: %q", got)
	}
}

func TestTheRecheckLimitAsANoticeSaysTheMessageWasSent(t *testing.T) {
	config := withBushiConfig(t)
	setLevel(t, config, "notice", ruleVerifierRecheckLimit)
	repo := repoOnBranch(t, "feat/x")
	for range 6 {
		verifierReported(t, repo, "agent_1", blockedReport("S1: unmet"))
	}
	ageVerdicts(t, repo)
	out := hookText(t, PreToolUseAgent, map[string]any{"session_id": "s1", "cwd": repo, "tool_name": "SendMessage", "tool_input": map[string]any{"to": "agent_1", "message": "Recheck"}})
	if refusedCall(out) || !strings.Contains(out, "notice only, the message is sent") || !strings.Contains(out, "blocked 6 times in a row") {
		t.Errorf("output = %s; want a notice that the message is sent", out)
	}
}

func TestBlockerLinesDropMarkersAndNotBlocking(t *testing.T) {
	report := "- a.go:3 pre-existing, info (not blocking)\n- **S1: unmet** - no test\n\nVerdict: blocked"
	if got := reportBlockers(report); !slices.Equal(got, []string{"**S1: unmet** - no test"}) {
		t.Errorf("Blockers = %q", got)
	}
	numbered := "1. S2: unmet: TestB fails\n* b.go:9 blocking: nil map\n2) c.go:1 non-blocking nit\n3. d.go:2 no blocking issue"
	if got := reportBlockers(numbered); !slices.Equal(got, []string{"S2: unmet: TestB fails", "b.go:9 blocking: nil map"}) {
		t.Errorf("Blockers = %q", got)
	}
}
