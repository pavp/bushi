package claude

import "testing"

// TestAResumedRecheckKeepsTheFirstBaselineToCreditTheBlockedCommits pins the range rule a resumed verifier
// follows: a pass that names only the fix leaves the blocked commits unverified, one that keeps the first
// report's baseline, or names no baseline, credits them.
func TestAResumedRecheckKeepsTheFirstBaselineToCreditTheBlockedCommits(t *testing.T) {
	for _, tt := range []struct {
		name              string
		firstBase, noBase bool
		wantClean         bool
	}{
		{name: "a pass naming only the fix", wantClean: false},
		{name: "a pass keeping the first baseline", firstBase: true, wantClean: true},
		{name: "reports without a baseline", noBase: true, wantClean: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			withBushiConfig(t)
			repo := repoOnBranch(t, "feat/x")
			base := shortHead(t, repo)
			threeHighRiskCommits(t, repo)
			blocked := shortHead(t, repo)
			first := "Verified: " + base + ".." + blocked
			if tt.noBase {
				first = "Verified: " + blocked
			}
			verifierReported(t, repo, "agent_1", "S1: unmet\n\n"+first+"\nVerdict: blocked")
			commitFile(t, repo, "internal/auth/b.go", "x\n", "fix(auth): correct\n\nRisk: item 2 (auth)")
			fix := shortHead(t, repo)
			line := "Verified: " + blocked + ".." + fix
			switch {
			case tt.firstBase:
				line = "Verified: " + base + ".." + fix
			case tt.noBase:
				line = "Verified: " + fix
			}
			verifierReported(t, repo, "agent_1", "S1: met\n\n"+line+"\nVerdict: pass")
			if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); (got == "") != tt.wantClean {
				t.Fatalf("push refusal %q, want refused: %v", got, !tt.wantClean)
			}
		})
	}
}
