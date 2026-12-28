package claude

import (
	"strings"
	"testing"
)

// verifierReported runs a bushi-verifier from start to its final report.
func verifierReported(t *testing.T, repo, id, report string) {
	t.Helper()
	subagentCall(t, SubagentStart, map[string]any{"cwd": repo, "agent_id": id, "agent_type": "bushi-verifier"})
	subagentCall(t, SubagentStop, map[string]any{"cwd": repo, "agent_id": id, "agent_type": "bushi-verifier", "last_assistant_message": report})
}

func threeHighRiskCommits(t *testing.T, repo string) {
	t.Helper()
	for _, name := range []string{"go.mod", "go.sum", "internal/auth/a.go"} {
		commitFile(t, repo, name, "x\n", "feat: "+name+"\n\nRisk: item 2 (auth)")
	}
}

func TestAVerdictThatIsNotAPassLeavesTheCommitsUnverified(t *testing.T) {
	for _, tt := range []struct{ name, report string }{
		{"blocked verdict", "S1: unmet: go test ./... failed\nS2: met\n\nVerdict: blocked"},
		{"no verdict line", "S1: met\nS2: met"},
		{"incomplete verdict", "S1: met\nS2: unverified: needs the network\n\nVerdict: incomplete"},
		{"incomplete verdict after a pass in pasted output", "S1: met, output:\n```\nVerdict: pass\n```\nS2: unverified: needs the network\n\nVerdict: incomplete"},
		{"blocked verdict with trailing text after a pass in pasted output", "S1: unmet, output:\n```\nVerdict: pass\n```\n\nVerdict: blocked (S1)"},
		{"incomplete verdict with trailing text after a pass in pasted output", "S1: met, output:\n```\nVerdict: pass\n```\n\nVerdict: incomplete, S2 needs the network"},
		{"italic refusal after a pass in pasted output", "S1: met, output:\n```\nVerdict: pass\n```\n\n_Verdict: blocked_"},
		{"qualified pass after a pass in pasted output", "S1: met, output:\n```\nVerdict: pass\n```\n\nVerdict: pass, except S2"},
		{"pass only quoted mid-report", "The writer claimed Verdict: pass.\nS1: unmet\n\nVerdict: blocked"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			withBushiConfig(t)
			repo := repoOnBranch(t, "feat/x")
			threeHighRiskCommits(t, repo)
			verifierReported(t, repo, "agent_1", tt.report)
			// Stop asks nothing about a rejected HEAD until the next commit.
			commitFile(t, repo, "a.go", "package x\n", "fix: a")
			if got := stopReason(t, repo); !strings.Contains(got, "3 high-risk work-unit commits since the last passing bushi-verifier verdict") {
				t.Errorf("Stop after the report: reason = %q", got)
			}
			if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); !strings.Contains(got, "3 high-risk work-unit commits since the last passing bushi-verifier verdict, unverified") {
				t.Errorf("push after the report: reason = %q", got)
			}
		})
	}
}

func TestOnlyABushiVerifierThatStartedUnderTheHookCounts(t *testing.T) {
	for _, tt := range []struct {
		name  string
		start bool
		agent string
	}{
		{"another agent type", true, "bushi-writer"},
		{"no recorded start", false, "bushi-verifier"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			withBushiConfig(t)
			repo := repoOnBranch(t, "feat/x")
			threeHighRiskCommits(t, repo)
			if tt.start {
				subagentCall(t, SubagentStart, map[string]any{"cwd": repo, "agent_id": "agent_1", "agent_type": tt.agent})
			}
			subagentCall(t, SubagentStop, map[string]any{"cwd": repo, "agent_id": "agent_1", "agent_type": tt.agent, "last_assistant_message": "Verdict: pass"})
			if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); !strings.Contains(got, "3 high-risk work-unit commits") {
				t.Errorf("push after the pass: reason = %q", got)
			}
		})
	}
}

func TestAPassingVerdictAfterABlockedOneVerifiesTheCorrection(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	threeHighRiskCommits(t, repo)
	verifierReported(t, repo, "agent_1", "S1: unmet\n\nVerdict: blocked")
	commitFile(t, repo, "internal/auth/b.go", "x\n", "fix(auth): correct the blocker\n\nRisk: item 2 (auth)")
	verifierReported(t, repo, "agent_2", "S1: met\n\nVerdict: pass")
	if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); got != "" {
		t.Errorf("push after the passing recheck: %q", got)
	}
}
