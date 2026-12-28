package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// commitFile writes name in repo and commits it with subject.
func commitFile(t *testing.T, repo, name, body, subject string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", name}, {"-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "-m", subject}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

func shortHead(t *testing.T, repo string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func stopReason(t *testing.T, repo string) string {
	t.Helper()
	dir, err := configDir()
	if err != nil {
		t.Fatal(err)
	}
	setLevel(t, dir, "off", ruleStopRisk)
	got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done.\n\nRisk: none"})
	if got.Decision != "block" {
		return ""
	}
	return got.Reason
}

func TestStopBlocksOnceAtThreeHighRiskCommitsSinceTheLastPassingVerdict(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	first := shortHead(t, repo)
	commitFile(t, repo, "package.json", "{}\n", "feat: add the package")
	commitFile(t, repo, "a.go", "package x\n", "feat: add a")
	if got := stopReason(t, repo); got != "" {
		t.Fatalf("two high-risk commits blocked: %q", got)
	}
	commitFile(t, repo, ".github/workflows/ci.yml", "on: push\n", "ci: add the workflow")
	third := shortHead(t, repo)
	got := stopReason(t, repo)
	if !strings.HasPrefix(got, "bushi dev: ") || !strings.Contains(got, "3 high-risk work-unit commits since the last passing bushi-verifier verdict") ||
		!strings.Contains(got, first+" feat: add the module (item 5)") || !strings.Contains(got, third+" ci: add the workflow (item 5)") ||
		!strings.Contains(got, "feat: add the package (item 5)") || strings.Contains(got, "add a (") {
		t.Errorf("third high-risk commit: reason = %q", got)
	}
	if got := stopReason(t, repo); got != "" {
		t.Errorf("blocked twice for the same commits: %q", got)
	}
	commitFile(t, repo, "go.sum", "x\n", "chore: add the sums")
	if got := stopReason(t, repo); got != "" {
		t.Errorf("blocked again before a verifier launch: %q", got)
	}
}

func TestStopBlocksAtTheFirstCommitNamingItemOneOrTwo(t *testing.T) {
	for _, c := range []struct{ name, subject, item string }{
		{"internal/auth/token.go", "feat(auth): add tokens", "(item 2)"},
		{"a.go", "feat: drop the column\n\nRisk: item 1 (drops stored data)", "(item 1)"},
	} {
		withBushiConfig(t)
		repo := repoOnBranch(t, "feat/x")
		commitFile(t, repo, c.name, "package x\n", c.subject)
		got := stopReason(t, repo)
		if !strings.Contains(got, "1 high-risk work-unit commit since the last passing bushi-verifier verdict") || !strings.Contains(got, "item 1 or 2 is due at its slice's close") || !strings.Contains(got, c.item) {
			t.Errorf("%s: reason = %q", c.name, got)
		}
		if got := stopReason(t, repo); got != "" {
			t.Errorf("%s: blocked twice for the same commit: %q", c.name, got)
		}
	}
}

func TestAMigrationPathAsksAtOnce(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "db/migrations/0001.sql", "x\n", "feat: migrate\n\nRisk: item 1 (migration)")
	if got := stopReason(t, repo); !strings.Contains(got, "1 high-risk work-unit commit since") || !strings.Contains(got, "(item 1)") {
		t.Errorf("reason = %q", got)
	}
}

func TestTheEarlyAskCountsEveryUnverifiedCommit(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "go.mod", "module x\n", "feat: mod")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat: auth")
	if got := stopReason(t, repo); !strings.Contains(got, "2 high-risk work-unit commits since") || !strings.Contains(got, "item 1 or 2 is due") {
		t.Errorf("reason = %q", got)
	}
}

func TestAnItemTwoCommitAsksAgainAfterAPass(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat: first auth")
	stopReason(t, repo)
	verifierRan(t, repo, "toolu_1")
	commitFile(t, repo, "internal/auth/b.go", "package auth\n", "feat: second auth")
	if got := stopReason(t, repo); !strings.Contains(got, "feat: second auth (item 2)") || strings.Contains(got, "first auth") {
		t.Errorf("reason = %q", got)
	}
}

func TestItemsThreeToSixWaitForTheBound(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	commitFile(t, repo, "a.go", "package x\n", "feat: parse\n\nRisk: item 3 (shared parser)")
	if got := stopReason(t, repo); got != "" {
		t.Errorf("two item 3-6 commits blocked: %q", got)
	}
}

func TestAVerifierLaunchRestartsTheHighRiskCount(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for i, name := range []string{"go.mod", "go.sum", ".github/workflows/a.yml"} {
		commitFile(t, repo, name, "x\n", "feat: high-risk "+string(rune('a'+i)))
	}
	verifierRan(t, repo, "toolu_1")
	commitFile(t, repo, ".github/workflows/b.yml", "x\n", "feat: high-risk d")
	commitFile(t, repo, ".github/workflows/c.yml", "x\n", "feat: high-risk e")
	if got := stopReason(t, repo); got != "" {
		t.Fatalf("commits before the verifier launch still counted: %q", got)
	}
	commitFile(t, repo, ".github/workflows/d.yml", "x\n", "feat: high-risk f")
	if got := stopReason(t, repo); !strings.Contains(got, "3 high-risk work-unit commits") || strings.Contains(got, "high-risk a") {
		t.Errorf("third high-risk commit after the launch: reason = %q", got)
	}
}

func TestAVerifierLaunchOnAnotherLineDoesNotCount(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/other")
	commitFile(t, repo, "go.mod", "module x\n", "feat: other line")
	verifierRan(t, repo, "toolu_1")
	if out, err := exec.Command("git", "-C", repo, "switch", "-q", "-c", "feat/x", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, name := range []string{"go.mod", "go.sum", "internal/auth/a.go"} {
		commitFile(t, repo, name, "y\n", "feat: "+name)
	}
	if got := stopReason(t, repo); !strings.Contains(got, "3 high-risk work-unit commits") {
		t.Errorf("a launch on a commit outside HEAD's history reset the count: reason = %q", got)
	}
}

func TestATrailerDeclaringAnItemCountsTheCommit(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "a.go", "package x\n", "feat: parse\n\nRisk: item 3 (shared parser)")
	commitFile(t, repo, "b.go", "package x\n", "feat: lock\n\nRisk: item 4 (lock order)")
	commitFile(t, repo, "c.go", "package x\n", "feat: plain\n\nRisk: none")
	if got := stopReason(t, repo); got != "" {
		t.Fatalf("a Risk: none commit counted: %q", got)
	}
	commitFile(t, repo, "d.go", "package x\n", "feat: untested\n\nRisk: item 6 (no test)")
	got := stopReason(t, repo)
	if !strings.Contains(got, "3 high-risk work-unit commits") || !strings.Contains(got, "feat: lock (item 4)") || strings.Contains(got, "feat: plain") {
		t.Errorf("trailer-declared commits: reason = %q", got)
	}
}

func TestCommitsMergedInFromAnotherBranchDoNotCount(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	verifierRan(t, repo, "toolu_1")
	gitIn(t, repo, "switch", "-q", "main")
	for _, name := range []string{"go.mod", "go.sum", "internal/auth/a.go"} {
		commitFile(t, repo, name, "x\n", "feat: main "+name)
	}
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "chore: merge main", "main")
	if got := stopReason(t, repo); got != "" {
		t.Errorf("commits merged in from main counted: %q", got)
	}
}

func TestABlockInOneWorktreeDoesNotSilenceAnother(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	for _, name := range []string{"go.mod", "go.sum", "internal/auth/a.go"} {
		commitFile(t, repo, name, "x\n", "feat: a "+name)
	}
	if got := stopReason(t, repo); got == "" {
		t.Fatal("first worktree: no block")
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt, "main")
	for _, name := range []string{"go.mod", "go.sum", "internal/auth/b.go"} {
		commitFile(t, wt, name, "y\n", "feat: b "+name)
	}
	if got := stopReason(t, wt); !strings.Contains(got, "3 high-risk work-unit commits") {
		t.Errorf("second worktree silenced by the first one's block: %q", got)
	}
}

func subagentCall(t *testing.T, hook func(io.Reader, io.Writer) error, input map[string]any) {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := hook(bytes.NewReader(raw), &out); err != nil || out.Len() > 0 {
		t.Fatalf("subagent hook: %v %s", err, out.String())
	}
}

// verifierAgentCall runs the hook for a bushi-verifier: SubagentStart when it starts, SubagentStop with a
// passing report once it finished.
func verifierAgentCall(t *testing.T, repo, id string, finished bool) {
	t.Helper()
	if !finished {
		subagentCall(t, SubagentStart, map[string]any{"cwd": repo, "session_id": "s1", "agent_id": id, "agent_type": "bushi-verifier"})
		return
	}
	subagentCall(t, SubagentStop, map[string]any{"cwd": repo, "session_id": "s1", "agent_id": id, "agent_type": "bushi-verifier", "last_assistant_message": "S1: met\n\nVerdict: pass"})
}

func verifierRan(t *testing.T, repo, id string) {
	t.Helper()
	verifierAgentCall(t, repo, id, false)
	verifierAgentCall(t, repo, id, true)
}

func TestStopChecksTheVerifierBoundWithBackgroundTasksPending(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, name := range []string{"go.mod", "go.sum", "internal/auth/a.go"} {
		commitFile(t, repo, name, "x\n", "feat: "+name)
	}
	background := map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Risk: security [R2] (auth), delivery [R5] (go.mod)", "background_tasks": []any{map[string]any{"id": "b1"}}}
	if got := runStop(t, background); got.Decision != "block" || !strings.Contains(got.Reason, "3 high-risk work-unit commits") {
		t.Errorf("a background task that is no verifier hid the bound: %+v", got)
	}
}

func TestStopWaitsForAVerifierRunningOnHead(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, name := range []string{"go.mod", "go.sum", "internal/auth/a.go"} {
		commitFile(t, repo, name, "x\n", "feat: "+name)
	}
	verifierAgentCall(t, repo, "agent_1", false)
	background := map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Risk: security [R2] (auth), delivery [R5] (go.mod)", "background_tasks": []any{map[string]any{"id": "agent_1"}}}
	if got := runStop(t, background); got.Decision != "" {
		t.Errorf("asked for a verifier while one runs on HEAD: %+v", got)
	}
	subagentCall(t, SubagentStop, map[string]any{"cwd": repo, "session_id": "s1", "agent_id": "agent_1", "agent_type": "bushi-verifier", "last_assistant_message": "S1: unverified\n\nVerdict: incomplete"})
	if got := stopReason(t, repo); !strings.Contains(got, "3 high-risk work-unit commits") {
		t.Errorf("no verdict after the wait: reason = %q", got)
	}
}

func TestAVerifierLaunchThatNeverRanLeavesTheCount(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, name := range []string{"go.mod", "go.sum"} {
		commitFile(t, repo, name, "x\n", "feat: "+name)
	}
	verifierAgentCall(t, repo, "toolu_denied", false)
	commitFile(t, repo, "internal/auth/a.go", "x\n", "feat: auth")
	if got := stopReason(t, repo); !strings.Contains(got, "3 high-risk work-unit commits") {
		t.Errorf("a launch that never ran restarted the count: %q", got)
	}
}

func TestTheBoundaryIsHEADWhenTheVerifierStarted(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	verifierAgentCall(t, repo, "toolu_1", false)
	for _, name := range []string{"go.mod", "go.sum", "internal/auth/a.go"} {
		commitFile(t, repo, name, "x\n", "feat: "+name)
	}
	verifierAgentCall(t, repo, "toolu_1", true)
	if got := stopReason(t, repo); !strings.Contains(got, "3 high-risk work-unit commits") {
		t.Errorf("commits made while the verifier ran were counted as verified: %q", got)
	}
}

func TestStopBlocksOnceOnADetachedHEAD(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, name := range []string{"go.mod", "go.sum", "internal/auth/a.go"} {
		commitFile(t, repo, name, "x\n", "feat: "+name)
	}
	gitIn(t, repo, "switch", "-q", "--detach")
	if got := stopReason(t, repo); !strings.Contains(got, "3 high-risk work-unit commits") {
		t.Errorf("detached HEAD: %q", got)
	}
	if got := stopReason(t, repo); got != "" {
		t.Errorf("detached HEAD blocked twice: %q", got)
	}
}

func TestCommitsMergedIntoATrackerCount(t *testing.T) {
	withBushiConfig(t)
	repo := trackerWithSlice(t, [2]string{"go.mod", "feat: add the module"}, [2]string{"go.sum", "feat: add the sums"}, [2]string{"internal/auth/a.go", "feat: add auth"})
	if got := stopReason(t, repo); !strings.Contains(got, "3 high-risk work-unit commits") || !strings.Contains(got, "feat: add auth (item 2)") {
		t.Errorf("high-risk commits merged into the tracker: reason = %q", got)
	}
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "3 high-risk work-unit commits since the last passing bushi-verifier verdict") {
		t.Errorf("publishing the tracker: problem = %q", got)
	}
}
