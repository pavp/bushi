package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerdictFormsOnlyAFinalPassVerifies(t *testing.T) {
	for _, tt := range []struct {
		name, report string
		verified     bool
	}{
		{"bold pass", "S1: met\n\n**Verdict: pass**", true},
		{"italic pass", "S1: met\n\n_Verdict: pass_", true},
		{"underscore bold pass", "S1: met\n\nVerdict: __pass__", true},
		{"upper case pass", "S1: met\n\nVERDICT: PASS", true},
		{"crlf pass", "S1: met\r\n\r\nVerdict: pass\r\n", true},
		{"bold blocked", "S1: unmet\n\n**Verdict: blocked**", false},
		{"passed is not pass", "S1: met\n\nVerdict: passed", false},
		{"pass with a qualifier", "S1: unmet\n\nVerdict: pass, but S3 unmet", false},
		{"the template placeholder", "S1: met\n\nVerdict: pass|blocked", false},
		{"pass inside a sentence then blocked", "The writer said Verdict: pass.\n\nVerdict: blocked", false},
		{"pass line then blocked line", "Verdict: pass\nS3: unmet\nVerdict: blocked", false},
		{"empty report", "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			withBushiConfig(t)
			repo := repoOnBranch(t, "feat/x")
			threeHighRiskCommits(t, repo)
			verifierReported(t, repo, "agent_1", tt.report)
			got := runPreToolUseBash(t, repo, "gh pr merge", "")
			if tt.verified && got != "" {
				t.Errorf("publish after %q: %q, want allowed", tt.report, got)
			}
			if !tt.verified && !strings.Contains(got, "3 high-risk work-unit commits since the last passing bushi-verifier verdict, unverified") {
				t.Errorf("publish after %q: %q, want denied", tt.report, got)
			}
		})
	}
}

func TestCommitsMadeWhileAPassingVerifierRanStayCounted(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	threeHighRiskCommits(t, repo)
	subagentCall(t, SubagentStart, map[string]any{"cwd": repo, "agent_id": "agent_1", "agent_type": "bushi-verifier"})
	commitFile(t, repo, "internal/auth/b.go", "x\n", "fix(auth): b\n\nRisk: item 2 (auth)")
	subagentCall(t, SubagentStop, map[string]any{"cwd": repo, "agent_id": "agent_1", "agent_type": "bushi-verifier", "last_assistant_message": "Verdict: pass"})
	if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); !strings.Contains(got, "1 high-risk work-unit commit since the last passing bushi-verifier verdict") || !strings.Contains(got, "fix(auth): b") {
		t.Errorf("push: %q", got)
	}
}

func TestALaunchRecordedBeforeVerdictsDoesNotVerify(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	threeHighRiskCommits(t, repo)
	head, err := gitOutput(repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	file, ok := verifierFile(repo)
	if !ok {
		t.Fatal("no verifier file")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	// The state an M13 install leaves after a bushi-verifier launch, whatever its verdict was.
	if err := os.WriteFile(file, []byte(`{"verified":["`+head+`"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); !strings.Contains(got, "3 high-risk work-unit commits") {
		t.Errorf("push on a launch-only record: %q", got)
	}
	if got := stopReason(t, repo); !strings.Contains(got, "3 high-risk work-unit commits") {
		t.Errorf("Stop on a launch-only record: %q", got)
	}
}
