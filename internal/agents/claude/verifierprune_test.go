package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func verifierStateOf(t *testing.T, repo string) (string, verifierState) {
	t.Helper()
	file, ok := verifierFile(repo)
	if !ok {
		t.Fatal("no verifier file")
	}
	return file, loadVerifier(file)
}

func writeVerifierState(t *testing.T, file string, st verifierState) {
	t.Helper()
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestARecordedVerdictDropsTheBlockedAndToldStateOfDeletedBranches(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "branch", "kept")
	orphan := filepath.Join(t.TempDir(), "orphan")
	gitIn(t, repo, "worktree", "add", "-q", "--orphan", "-b", "unborn", orphan)
	file, _ := verifierStateOf(t, repo)
	at := time.Unix(1700000000, 0).UTC()
	writeVerifierState(t, file, verifierState{
		Verdicts: []verdict{{Head: "abc", Branch: "gone", At: at}},
		Started:  []startedVerifier{{ID: "other", Head: "abc"}},
		Blocked:  map[string]string{"gone": "a", "feat/x": "b", "HEAD": "c", "kept": "d", "unborn": "e"},
		Told:     map[string]time.Time{"gone": at, "feat/x": at},
	})
	verifierRan(t, repo, "v1")
	_, st := verifierStateOf(t, repo)
	for _, k := range []string{"feat/x", "HEAD", "kept", "unborn"} {
		if _, ok := st.Blocked[k]; !ok {
			t.Errorf("blocked state of the live key %q was dropped: %v", k, st.Blocked)
		}
	}
	if _, ok := st.Blocked["gone"]; ok {
		t.Errorf("blocked state of the deleted branch was kept: %v", st.Blocked)
	}
	if _, ok := st.Told["gone"]; ok || !st.Told["feat/x"].Equal(at) {
		t.Errorf("told = %v; want only feat/x", st.Told)
	}
	if len(st.Verdicts) == 0 || st.Verdicts[0].Branch != "gone" {
		t.Errorf("verdicts of the deleted branch changed: %+v", st.Verdicts)
	}
	if len(st.Started) != 1 || st.Started[0].ID != "other" {
		t.Errorf("started entries changed: %+v", st.Started)
	}
}

func TestADetachedWorktreeStillBlocksOnceAfterAVerdictElsewhere(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, name := range []string{"go.mod", "go.sum", "internal/auth/a.go"} {
		commitFile(t, repo, name, "x\n", "feat: "+name)
	}
	gitIn(t, repo, "switch", "-q", "--detach")
	if got := stopReason(t, repo); !strings.Contains(got, "3 high-risk work-unit commits") {
		t.Fatalf("detached HEAD: %q", got)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt, "main")
	verifierRan(t, wt, "v1")
	if got := stopReason(t, repo); got != "" {
		t.Errorf("a verdict in another worktree made the detached HEAD block again: %q", got)
	}
}

func TestABranchNamedLikeATagKeepsItsBlockedState(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "v1")
	gitIn(t, repo, "tag", "v1")
	for _, name := range []string{"go.mod", "go.sum", "internal/auth/a.go"} {
		commitFile(t, repo, name, "x\n", "feat: "+name)
	}
	if got := stopReason(t, repo); !strings.Contains(got, "3 high-risk work-unit commits") {
		t.Fatalf("branch v1: %q", got)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt, "main")
	verifierRan(t, wt, "v1-run")
	if got := stopReason(t, repo); got != "" {
		t.Errorf("a verdict elsewhere made the branch named like a tag block again: %q", got)
	}
}

func TestBranchStateStaysWhenGitCannotListBranches(t *testing.T) {
	st := verifierState{Blocked: map[string]string{"gone": "a"}, Told: map[string]time.Time{"gone": {}}}
	pruneBranchState(&st, t.TempDir())
	if len(st.Blocked) != 1 || len(st.Told) != 1 {
		t.Errorf("state dropped outside a repository: %+v", st)
	}
}
