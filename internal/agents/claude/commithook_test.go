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

// runPreToolUseBash returns the deny reason, or "" when the hook let the command run.
func runPreToolUseBash(t *testing.T, cwd, command, agent string) string {
	t.Helper()
	decision, reason := preToolUseBashDecision(t, cwd, command, agent)
	if decision != "" && decision != "deny" {
		t.Fatalf("decision %q, want deny: %s", decision, reason)
	}
	return reason
}

func preToolUseBashDecision(t *testing.T, cwd, command, agent string) (string, string) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"cwd": cwd, "agent_type": agent, "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := PreToolUseBash(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return "", ""
	}
	var got struct {
		HookSpecificOutput struct {
			HookEventName            string `json:"hookEventName"`
			PermissionDecision       string `json:"permissionDecision"`
			PermissionDecisionReason string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}
	h := got.HookSpecificOutput
	if h.HookEventName != "PreToolUse" || h.PermissionDecision == "" || h.PermissionDecisionReason == "" {
		t.Fatalf("output is not a PreToolUse decision with a reason: %s", out.String())
	}
	return h.PermissionDecision, h.PermissionDecisionReason
}

// sizedDoc is a document for feat/demo whose slice starts at the repository's first commit.
func sizedDoc(t *testing.T, repo, budget string) string {
	t.Helper()
	base, err := exec.Command("git", "-C", repo, "rev-parse", "--short", "main").Output()
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(hookDoc, "base-commit: b850a76", "base-commit: "+strings.TrimSpace(string(base)), 1)
	return putDoc(t, repo, "demo", strings.Replace(doc, "budget: 400", "budget: "+budget, 1))
}

func TestPreToolUseBashDeniesASliceOverBudgetOnTheStagedDiff(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	path := sizedDoc(t, repo, "5")
	stage(t, repo, "a.txt", "1\n2\n3\n")
	if out, err := exec.Command("git", "-C", repo, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "-m", "feat: a").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
	stage(t, repo, "b.txt", "1\n2\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: b"`, ""); got != "" {
		t.Errorf("5 lines against a budget of 5: %q", got)
	}
	stage(t, repo, "b.txt", "1\n2\n3\n4\n")
	stage(t, repo, "go.sum", "x\ny\nz\n")
	got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: b"`, "bushi-writer")
	for _, want := range []string{"7 changed lines", "budget of 5", path, "bushi-slice-diff", "budget: exception"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason lacks %q: %q", want, got)
		}
	}
	sizedDoc(t, repo, "exception")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 5 (go.sum)" && git commit -m "feat: b"`, ""); got != "" {
		t.Errorf("under budget: exception: %q", got)
	}
}

func TestPreToolUseBashToleratesFivePercentOverADefaultDocumentBudget(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	path := sizedDoc(t, repo, "20")
	commit := `echo "Risk: none" && git commit -m "feat: a"`
	stage(t, repo, "a.txt", strings.Repeat("x\n", 21))
	if got := runPreToolUseBash(t, repo, commit, ""); got != "" {
		t.Errorf("21 lines against a default budget of 20: %q", got)
	}
	stage(t, repo, "a.txt", strings.Repeat("x\n", 22))
	if got := runPreToolUseBash(t, repo, commit, ""); !strings.Contains(got, "22 changed lines") || !strings.Contains(got, "over its budget of 20") {
		t.Errorf("22 lines against a default budget of 20: %q", got)
	}
	stage(t, repo, "a.txt", strings.Repeat("x\n", 21))
	doc, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"a budget the user named":  strings.Replace(string(doc), "budget-source: default", "budget-source: user", 1),
		"a slice row's own budget": strings.Replace(string(doc), "slices:\n", "slices:\n  - 1 first T1 budget=20\n", 1),
	} {
		if src == string(doc) {
			t.Fatalf("%s: the document did not change", name)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := runPreToolUseBash(t, repo, commit, ""); !strings.Contains(got, "21 changed lines") || !strings.Contains(got, "over its budget of 20") {
			t.Errorf("21 lines against %s of 20: %q", name, got)
		}
	}
}

func TestPreToolUseBashDeniesStagedSecrets(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	key := "AKIA" + "ABCDEFGHIJKLMNOP"
	stage(t, repo, "conf.go", "package conf\n\nconst id = \""+key+"\"\n")
	stage(t, repo, ".env", "TOKEN=x\n")
	stage(t, repo, ".env.example", "TOKEN=\n")
	decision, reason := preToolUseBashDecision(t, repo, `echo "Risk: none" && git commit -m "feat: conf"`, "")
	if decision != "deny" {
		t.Fatalf("decision %q: %s", decision, reason)
	}
	for _, want := range []string{"conf.go:3", "AWS access key", ".env", "the user"} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason lacks %q: %q", want, reason)
		}
	}
	if strings.Contains(reason, key) || strings.Contains(reason, ".env.example") {
		t.Errorf("reason shows the secret or flags the example file: %q", reason)
	}
	got := runPreToolUseBash(t, repo, `git commit -m "wip"`, "")
	if !strings.Contains(got, "Conventional Commit") || !strings.Contains(got, "conf.go:3") {
		t.Errorf("a deny keeps the secret finding: %q", got)
	}
}

func gitIn(t *testing.T, repo string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func stage(t *testing.T, repo, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repo, "add", name).CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
}

func TestPreToolUseBashDeniesStagedConflictMarkersInEveryAgent(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "ok.md", "Title\n=======\n")
	stage(t, repo, "a.txt", "keep\n<<<<<<< HEAD\nx\n=======\ny\n>>>>>>> other\n")
	for _, agent := range []string{"", "bushi-writer"} {
		got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: add a"`, agent)
		for _, want := range []string{"conflict marker", "a.txt:2", "a.txt:6"} {
			if !strings.Contains(got, want) {
				t.Errorf("agent %q: reason lacks %q: %q", agent, want, got)
			}
		}
		if strings.Contains(got, "ok.md") {
			t.Errorf("agent %q: a setext underline counted as a marker: %q", agent, got)
		}
	}
}

func TestPreToolUseBashChecksTheTrackedChangesOfACommitAll(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "one\n")
	if out, err := exec.Command("git", "-C", repo, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "-m", "a").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte(">>>>>>> theirs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "fix: a"`, ""); got != "" {
		t.Errorf("unstaged change checked without -a: %q", got)
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -am "fix: a"`, ""); !strings.Contains(got, "a.txt:1") {
		t.Errorf("-a: %q", got)
	}
}

func TestPreToolUseBashDeniesANonConventionalSubject(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "a\n")
	heredoc := "git commit -m \"$(cat <<'EOF'\n%s\n\nBody line.\nEOF\n)\"; echo \"Risk: none\""
	for _, cmd := range []string{
		`git commit -m "Update stuff"`,
		`git -c user.name=x commit -am 'Update stuff'`,
		`git add . && git commit --message="Update stuff" -m "feat: body is not the subject"; echo "Risk: none"`,
		`cd ` + repo + ` && git commit -m"Update stuff"`,
		`git -C ` + repo + ` commit --message "Update stuff"`,
		strings.Replace(heredoc, "%s", "Update stuff", 1),
	} {
		got := runPreToolUseBash(t, t.TempDir(), cmd, "")
		if strings.HasPrefix(cmd, "git commit") || strings.HasPrefix(cmd, "git -c") || strings.HasPrefix(cmd, "git add") {
			got = runPreToolUseBash(t, repo, cmd, "")
		}
		if !strings.Contains(got, "Conventional Commit") || !strings.Contains(got, `"Update stuff"`) {
			t.Errorf("%s: reason %q", cmd, got)
		}
	}
	for _, cmd := range []string{
		`echo "Risk: none" && git commit -m "feat(hooks): add a"`,
		`echo "Risk: none" && git commit -m 'fix!: drop it' -m "Update stuff"`,
		strings.Replace(heredoc, "%s", "refactor(core): tidy", 1),
		`echo "Risk: none" && git commit -F msg.txt`,
		`echo "Risk: none" && git commit --amend --no-edit`,
		`echo "Risk: none" && git commit --fixup HEAD`,
		`git status && git log --grep commit`,
		`git commit-tree HEAD^{tree} -m "Update stuff"`,
		`echo git commit -m "Update stuff"`,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s: denied: %q", cmd, got)
		}
	}
}

func TestPreToolUseBashDeniesTheDefaultBranchWhileADocumentOwnsOpenWork(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "a\n")
	path := putDoc(t, repo, "demo", hookDoc)
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); got != "" {
		t.Errorf("on the document's branch: %q", got)
	}
	if out, err := exec.Command("git", "-C", repo, "switch", "-q", "main").CombinedOutput(); err != nil {
		t.Fatalf("git switch: %v %s", err, out)
	}
	got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, "")
	for _, want := range []string{"default branch main", path, "git switch feat/demo"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason lacks %q: %q", want, got)
		}
	}
	putDoc(t, repo, "demo", strings.Replace(hookDoc, "- [ ] T1", "- [?] T1", 1))
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); !strings.Contains(got, "default branch main") {
		t.Errorf("a document whose only open task is parked still owns its branch: %q", got)
	}
	putDoc(t, repo, "demo", strings.Replace(hookDoc, "- [ ] T1", "- [x] T1", 1))
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); got != "" {
		t.Errorf("a document with no open task: %q", got)
	}
}

func TestPreToolUseBashDeniesStagingBeforeACommitInOneCommand(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	other := repoOnBranch(t, "feat/other")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("<<<<<<< HEAD\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		`echo "Risk: none" && git add -A && git commit -m "feat: a"`,
		`echo "Risk: none" && git -C ` + repo + ` add a.txt; git commit -m "feat: a"`,
		`echo "Risk: none" && git stash pop && git commit -m "feat: a"`,
		`echo "Risk: none" && git restore --staged a.txt && git commit -m "feat: a"`,
	} {
		got := runPreToolUseBash(t, repo, cmd, "")
		if !strings.Contains(got, "run the git add (or other staging command) as its own Bash command") {
			t.Errorf("%s: reason %q", cmd, got)
		}
		if strings.Contains(got, "conflict marker") {
			t.Errorf("%s: diff checks ran on the stale index: %q", cmd, got)
		}
	}
	for _, cmd := range []string{
		`echo "Risk: none" && git commit -m "feat: a" && git add -A`,
		`echo "Risk: none" && git status && git diff --cached && git commit -m "feat: a"`,
		`echo "Risk: none" && git -C ` + other + ` add . && git commit -m "feat: a"`,
		`echo "Risk: none" && git restore a.txt && git commit -m "feat: a"`,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s: denied: %q", cmd, got)
		}
	}
}

func TestPreToolUseBashReadsRedirectionsVariablesAndHeredocBodies(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "++ not a header\n<<<<<<< HEAD\n")
	for _, cmd := range []string{
		`echo "Risk: none" && git commit -m "feat: a" 2>&1`,
		`echo "Risk: none" && git commit -m "feat: a" 2>&1 | tail -3`,
		`echo "Risk: none" && git commit -m "feat: a" > /dev/null`,
		`echo "Risk: none" && git commit -m "feat: a" >/dev/null 2>&1`,
		`echo "Risk: none" && git commit -m "feat: a" &>/dev/null`,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "a.txt:2") {
			t.Errorf("%s: marker missed: %q", cmd, got)
		}
	}
	clean := repoOnBranch(t, "feat/demo")
	stage(t, clean, "a.txt", "a\n")
	for _, cmd := range []string{
		`MSG="feat: a"; git commit -m "$MSG"; echo "Risk: none"`,
		`git commit -m "${MSG}"; echo "Risk: none"`,
		"gh pr create --body-file - <<'EOF'\ngit commit -m \"wip\"\nEOF",
		"cat <<-EOF > notes.txt\n\tgit commit -m wip\n\tEOF\ngit commit -m \"feat: a\"; echo \"Risk: none\"",
	} {
		if got := runPreToolUseBash(t, clean, cmd, ""); got != "" {
			t.Errorf("%s: denied: %q", cmd, got)
		}
	}
	if got := runPreToolUseBash(t, clean, "cat <<EOF > x\nbody\nEOF\ngit commit -m wip", ""); !strings.Contains(got, "Conventional Commit") {
		t.Errorf("a commit after a heredoc: %q", got)
	}
	if got := runPreToolUseBash(t, clean, `echo "Risk: none" && git stash && git commit -m "feat: a"`, ""); !strings.Contains(got, "changes the index") {
		t.Errorf("git stash before a commit: %q", got)
	}
}

func TestPreToolUseBashMeasuresOnlyThePathspecOfACommit(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	sizedDoc(t, repo, "5")
	stage(t, repo, "a.txt", "1\n")
	stage(t, repo, "b.txt", "1\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("1\n2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "b.txt"), []byte(strings.Repeat("x\n", 20)), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a" -- a.txt`, ""); got != "" {
		t.Errorf("unstaged b.txt counted: %q", got)
	}
	stage(t, repo, "b.txt", strings.Repeat("x\n", 20))
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a" a.txt`, ""); got != "" {
		t.Errorf("staged b.txt counted for a pathspec commit: %q", got)
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); !strings.Contains(got, "over its budget") {
		t.Errorf("the staged b.txt: %q", got)
	}
}

func TestPreToolUseBashSecretFormatsAndFirstCommits(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	stage(t, repo, "k.txt", "gh"+"p_"+strings.Repeat("A", 36)+"\n")
	if d, r := preToolUseBashDecision(t, repo, `echo "Risk: none" && git commit -am "feat: init"`, ""); d != "deny" {
		t.Errorf("first commit -a: decision %q: %s", d, r)
	}
	repo = repoOnBranch(t, "feat/demo")
	for name, line := range map[string]string{
		"OpenAI API key": "sk-" + "proj-" + strings.Repeat("Ab_-", 15),
		"private key":    "-----BEGIN PGP PRIVATE " + "KEY BLOCK-----",
		"GitLab token":   "glpat-" + strings.Repeat("x", 20),
	} {
		stage(t, repo, "s.txt", line+"\n")
		if d, r := preToolUseBashDecision(t, repo, `echo "Risk: none" && git commit -m "feat: s"`, ""); d != "deny" || !strings.Contains(r, name) {
			t.Errorf("%s: decision %q: %s", name, d, r)
		}
	}
	stage(t, repo, "s.txt", "AKIA"+"IOSFODNN7EXAMPLE\n")
	if d, r := preToolUseBashDecision(t, repo, `echo "Risk: none" && git commit -m "feat: s"`, ""); d != "" {
		t.Errorf("the AWS documentation key: %q %s", d, r)
	}
	stage(t, repo, "env.txt", "A=1\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: env")
	gitIn(t, repo, "mv", "env.txt", ".env")
	if d, r := preToolUseBashDecision(t, repo, `echo "Risk: none" && git commit -m "feat: s"`, ""); d != "deny" || !strings.Contains(r, ".env") {
		t.Errorf("a file renamed to .env: %q %s", d, r)
	}
}

func TestPreToolUseBashListsEveryFailedCheck(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", hookDoc)
	if out, err := exec.Command("git", "-C", repo, "switch", "-q", "main").CombinedOutput(); err != nil {
		t.Fatalf("git switch: %v %s", err, out)
	}
	stage(t, repo, "a.txt", "<<<<<<< HEAD\n")
	got := runPreToolUseBash(t, repo, `git commit -m "wip"`, "")
	for _, want := range []string{"conflict marker", "Conventional Commit", "default branch"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason lacks %q: %q", want, got)
		}
	}
}

func TestCommitCallsSeeThroughWrappers(t *testing.T) {
	for _, cmd := range []string{"env git commit -m 'fix: a'", "command git commit -m 'fix: a'", "bash -c \"git commit -m 'fix: a'\"", "FOO=1 env BAR=2 sh -c 'cd sub && git commit -m x'"} {
		if got := commitCalls(cmd, "/r"); len(got) != 1 {
			t.Errorf("%s: %d commit calls", cmd, len(got))
		}
	}
	if got := commitCalls("sh -c 'cd sub && git commit -m x'", "/r"); len(got) == 1 && got[0].dir != "/r/sub" {
		t.Errorf("dir = %s, want /r/sub", got[0].dir)
	}
}

func TestPublishChecksWrapperEdges(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a\n\nRisk: item 2 (auth)")
	for _, cmd := range []string{"/usr/bin/env git push", "env -iu HOME git push"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "1 high-risk work-unit commit") {
			t.Errorf("%s: %q, want the push checked", cmd, got)
		}
	}
	if got := runPreToolUseBash(t, repo, "command -pv git push", ""); got != "" {
		t.Errorf("command -pv runs nothing, got %q", got)
	}
}

func TestDeletingABranchMergedIntoTheRemoteDefaultBranchIsAllowedWhileLocalMainIsStale(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/old")
	commitFile(t, repo, "a.go", "package x\n", "feat: a\n\nRisk: none")
	gitIn(t, repo, "switch", "-q", "-c", "feat/other", "main")
	commitFile(t, repo, "b.go", "package x\n", "feat: b\n\nRisk: none")
	remote := t.TempDir()
	gitIn(t, remote, "init", "-q", "--bare", "-b", "main")
	gitIn(t, repo, "remote", "add", "origin", remote)
	gitIn(t, repo, "push", "-q", "origin", "main", "feat/old", "feat/other")
	gitIn(t, repo, "push", "-q", "origin", "feat/old:main")
	gitIn(t, repo, "fetch", "-q", "origin")
	gitIn(t, repo, "switch", "-q", "-c", "feat/x", "main")
	for _, cmd := range []string{"git push origin --delete feat/old", "git push origin :feat/old"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s with feat/old merged into origin/main and local main stale: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"git push origin --delete feat/other", "git push origin --delete feat/missing"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "is not merged into main") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}
