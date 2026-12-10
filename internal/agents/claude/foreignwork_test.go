package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// commitAuthoredBy commits one file as written by author, an "Name <email>" string, as a bot or a
// teammate pushes it; the committer stays the local test identity.
func commitAuthoredBy(t *testing.T, repo, author, name, body, subject string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", name)
	gitIn(t, repo, "commit", "-q", "--author", author, "-m", subject)
	return shortHead(t, repo)
}

const dependabot = "dependabot[bot] <49699333+dependabot[bot]@users.noreply.github.com>"

func TestWorkTheUserDidNotAuthorNeverWaitsForAVerifier(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	bump := commitAuthoredBy(t, repo, dependabot, "package.json", "{}\n", "chore(deps): bump left-pad")
	migration := commitAuthoredBy(t, repo, "Teammate <mate@example.com>", "migrations/001.sql", "create table t();\n", "feat: add table")
	auth := commitAuthoredBy(t, repo, "Teammate <MATE@example.com>", "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
	for _, cmd := range []string{"gh pr merge --merge", "gh pr create --fill", "git push -u origin feat/x"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); strings.Contains(got, "high-risk work-unit commit") {
			t.Errorf("%s with only foreign commits: %q", cmd, got)
		}
	}
	if got := stopReason(t, repo); strings.Contains(got, "high-risk work-unit commit") {
		t.Errorf("Stop with only foreign commits: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "main")
	if got := runPreToolUseBash(t, repo, "gh pr merge feat/x --merge", ""); got != "" {
		t.Errorf("merging a foreign local branch from main: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "feat/x")
	commitFile(t, repo, "go.mod", "module x\n", "chore: pin go\n\nRisk: item 5 (go.mod)")
	own := shortHead(t, repo)
	got := runPreToolUseBash(t, repo, "gh pr merge --merge", "")
	if !strings.Contains(got, "1 high-risk work-unit commit") || !strings.Contains(got, own) {
		t.Errorf("an own commit on a foreign branch is not counted: %q", got)
	}
	for _, sha := range []string{bump, migration, auth} {
		if strings.Contains(got, sha) {
			t.Errorf("foreign commit %s listed: %q", sha, got)
		}
	}
}

func TestWithoutALocalEmailEveryCommitCounts(t *testing.T) {
	withBushiConfig(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	repo := repoOnBranch(t, "feat/x")
	bump := commitAuthoredBy(t, repo, dependabot, "package.json", "{}\n", "chore(deps): bump left-pad")
	if got := runPreToolUseBash(t, repo, "gh pr merge --merge", ""); !strings.Contains(got, bump) {
		t.Errorf("with no user.email the foreign commit must count: %q", got)
	}
}

func TestStopCountsOnlyTheUsersOwnCommitsTowardTheBound(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for i, name := range []string{"package.json", "yarn.lock", "go.sum"} {
		commitAuthoredBy(t, repo, dependabot, name, strings.Repeat("x", i+1)+"\n", "chore(deps): bump "+name)
	}
	commitAuthoredBy(t, repo, "Teammate <mate@example.com>", "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
	if got := stopReason(t, repo); strings.Contains(got, "high-risk work-unit commit") {
		t.Errorf("Stop with four foreign high-risk commits: %q", got)
	}
	for _, name := range []string{"Cargo.toml", "Gemfile", "pom.xml"} {
		commitFile(t, repo, name, "x\n", "chore: add "+name+"\n\nRisk: item 5 ("+name+")")
	}
	got := stopReason(t, repo)
	if !strings.Contains(got, "3 high-risk work-unit commits since") || strings.Contains(got, "bump") || strings.Contains(got, "add tokens") {
		t.Errorf("Stop must count the three own commits only: %q", got)
	}
}

func TestMissingPullRequestHeadNamesTheFetch(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	saved := prHead
	t.Cleanup(func() { prHead = saved })
	prHead = func(string, string, string) (string, error) { return strings.Repeat("a", 40), nil }
	for cmd, fetch := range map[string]string{
		"gh pr merge 206 --merge":                        "git fetch origin main pull/206/head",
		"gh pr merge https://github.com/o/r/pull/207 -s": "git fetch origin main pull/207/head",
		"gh pr merge dependabot/npm/left-pad --merge":    "git fetch origin main dependabot/npm/left-pad",
	} {
		got := runPreToolUseBash(t, repo, cmd, "")
		if !strings.Contains(got, fetch) || !strings.Contains(got, "as its own command") || !strings.Contains(got, "check out the pull request's branch") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestCommitAsAnotherAuthorIsDenied(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	stage(t, repo, "a.go", "package x\n")
	for _, cmd := range []string{
		`echo "Risk: none" && git commit --author "Bot <bot@example.com>" -m "feat: a"`,
		`echo "Risk: none" && git commit --author="Bot <bot@example.com>" -m "feat: a"`,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "--author") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); strings.Contains(got, "author") {
		t.Errorf("a plain commit: %q", got)
	}
}

func TestAmendingAForeignCommitIsDenied(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitAuthoredBy(t, repo, dependabot, "package.json", "{}\n", "chore(deps): bump left-pad")
	stage(t, repo, "a.go", "package x\n")
	amend := `echo "Risk: item 5 (package.json)" && git commit --amend -m "chore(deps): bump left-pad"`
	if got := runPreToolUseBash(t, repo, amend, ""); !strings.Contains(got, "amend") || !strings.Contains(got, "dependabot") {
		t.Errorf("amending a foreign HEAD: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: a", "-m", "Risk: none")
	stage(t, repo, "b.go", "package x\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit --amend -m "feat: a"`, ""); got != "" {
		t.Errorf("amending an own HEAD: %q", got)
	}
	if out, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%ae").Output(); err != nil || strings.TrimSpace(string(out)) != "t@e" {
		t.Fatalf("fixture HEAD author: %q %v", out, err)
	}
}

func TestAbbreviatedAuthorAndAmendAreDenied(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	stage(t, repo, "a.go", "package x\n")
	for _, cmd := range []string{
		`echo "Risk: none" && git commit --auth="Bot <b@e>" -m "feat: a"`,
		`echo "Risk: none" && git commit --autho "Bot <b@e>" -m "feat: a"`,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "--author") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	commitAuthoredBy(t, repo, dependabot, "package.json", "{}\n", "chore(deps): bump left-pad")
	stage(t, repo, "b.go", "package x\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 5 (package.json)" && git commit --amen -m "chore(deps): x"`, ""); !strings.Contains(got, "amend") {
		t.Errorf("--amen on a foreign HEAD: %q", got)
	}
}

func TestReusingAForeignCommitsMessageIsDenied(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	bump := commitAuthoredBy(t, repo, dependabot, "package.json", "{}\n", "chore(deps): bump left-pad\n\nRisk: item 5 (package.json)")
	commitFile(t, repo, "a.go", "package x\n", "feat: a\n\nRisk: none")
	mine := shortHead(t, repo)
	stage(t, repo, "z.go", "package x\n")
	for _, cmd := range []string{
		"git commit -C " + bump,
		"git commit -c " + bump,
		"git commit -C" + bump,
		"git commit --reuse-message=" + bump,
		"git commit --reedit-message " + bump,
		"git commit --reu=" + bump,
		"git commit -C " + bump + ` -m "feat: z"; echo "Risk: item 2 (auth)"`,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "copy the author of") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	if got := runPreToolUseBash(t, repo, "git commit -C "+mine, ""); strings.Contains(got, "author") {
		t.Errorf("reusing an own commit's message: %q", got)
	}
}

func TestOwnCommitsAloneAreListedOnPushAndPullRequestCreation(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	bump := commitAuthoredBy(t, repo, dependabot, "package.json", "{}\n", "chore(deps): bump left-pad")
	commitFile(t, repo, "go.mod", "module x\n", "chore: pin go\n\nRisk: item 5 (go.mod)")
	own := shortHead(t, repo)
	for _, cmd := range []string{"git push -u origin feat/x", "gh pr create --fill"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "1 high-risk work-unit commit") || !strings.Contains(got, own) || strings.Contains(got, bump) {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestVerifierDueSkipsAForeignHead(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitAuthoredBy(t, repo, "Teammate <mate@example.com>", "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	if got := verifierDue(repo); got != "" {
		t.Errorf("a foreign HEAD naming item 2: %q", got)
	}
	commitFile(t, repo, "internal/auth/b.go", "package auth\n", "feat(auth): add b\n\nRisk: item 2 (auth)")
	if got := verifierDue(repo); !strings.Contains(got, "names item 2") {
		t.Errorf("an own HEAD naming item 2: %q", got)
	}
}

func TestIdentityDenialCoversEveryOptionSpelling(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "a.go", "package x\n", "feat: a\n\nRisk: none")
	mine := shortHead(t, repo)
	bump := commitAuthoredBy(t, repo, dependabot, "package.json", "{}\n", "chore(deps): bump left-pad\n\nRisk: item 5 (package.json)")
	stage(t, repo, "z.go", "package x\n")
	m := ` -m "fix(a): change"; echo "Risk: none"`
	for _, cmd := range []string{
		"git commit --au=\"O <o@y>\"" + m, "git commit --am" + m,
		"git commit -c" + bump, "git commit -aC" + bump, "git commit -vC " + bump, "git commit -qc" + bump,
		"git commit -C HEAD", "git commit -C main~0 -C " + bump, "git commit -C " + bump + " -- z.go", "git commit --reed=" + bump,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "someone else's work") && !strings.Contains(got, "their work") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"git commit -c " + mine, "git commit --reuse-message=" + mine} {
		if got := runPreToolUseBash(t, repo, cmd, ""); strings.Contains(got, "author") {
			t.Errorf("%s reuses an own commit: %q", cmd, got)
		}
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: z", "-m", "Risk: none")
	stage(t, repo, "y.go", "package x\n")
	for _, cmd := range []string{"git commit --amen" + m, "git commit -C HEAD --amend"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); strings.Contains(got, "author") {
			t.Errorf("%s on an own HEAD: %q", cmd, got)
		}
	}
}
