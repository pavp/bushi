package claude

import (
	"strings"
	"testing"
)

// identityRepo is a repository on a feature branch whose user.email is me@example.com, with a file staged,
// so a commit that passes every other check is let through.
func identityRepo(t *testing.T) string {
	t.Helper()
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "config", "user.email", "me@example.com")
	stage(t, repo, "a.txt", "x\n")
	return repo
}

const identityMessage = `commit -m "feat: a"; echo "Risk: none"`

func TestCommitHookRefusesAnAuthorEmailOtherThanUserEmail(t *testing.T) {
	repo := identityRepo(t)
	for _, cmd := range []string{
		"git -c user.email=bot@example.com " + identityMessage,
		"git -c author.email=bot@example.com " + identityMessage,
		"git -c USER.Email=bot@example.com " + identityMessage,
		"git -c user.name=x -c user.email=bot@example.com " + identityMessage,
		"git -C " + repo + " -c user.email=bot@example.com " + identityMessage,
		"GIT_AUTHOR_EMAIL=bot@example.com git " + identityMessage,
		"GIT_AUTHOR_EMAIL=bot@example.com FOO=1 git " + identityMessage,
		"env GIT_AUTHOR_EMAIL=bot@example.com git " + identityMessage,
		"env -i GIT_AUTHOR_EMAIL=bot@example.com git " + identityMessage,
		"export GIT_AUTHOR_EMAIL=bot@example.com && git " + identityMessage,
		"export FOO=1 GIT_AUTHOR_EMAIL=bot@example.com; git " + identityMessage,
		"declare -x GIT_AUTHOR_EMAIL=bot@example.com; git " + identityMessage,
		"typeset -x GIT_AUTHOR_EMAIL=bot@example.com; git " + identityMessage,
		"declare -gx GIT_AUTHOR_EMAIL=bot@example.com && git " + identityMessage,
		"GIT_AUTHOR_EMAIL=bot@example.com; git " + identityMessage,
		"bash -c 'GIT_AUTHOR_EMAIL=bot@example.com git " + identityMessage + "'",
		"GIT_AUTHOR_EMAIL=bot@example.com bash -c 'git " + identityMessage + "'",
		"export GIT_AUTHOR_EMAIL=bot@example.com; sh -c 'git " + identityMessage + "'",
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.email GIT_CONFIG_VALUE_0=bot@example.com git " + identityMessage,
		"GIT_CONFIG_COUNT=2 GIT_CONFIG_KEY_0=core.x GIT_CONFIG_VALUE_0=1 GIT_CONFIG_KEY_1=author.email GIT_CONFIG_VALUE_1=bot@example.com git " + identityMessage,
		"git -c user.email=me@example.com -c user.email=bot@example.com " + identityMessage,
		"command git -c user.email=bot@example.com " + identityMessage,
		"env -u FOO GIT_AUTHOR_EMAIL=bot@example.com git " + identityMessage,
		"env -- GIT_AUTHOR_EMAIL=bot@example.com git " + identityMessage,
		"echo hi | GIT_AUTHOR_EMAIL=bot@example.com git " + identityMessage,
		"( GIT_AUTHOR_EMAIL=bot@example.com git " + identityMessage + " )",
		"export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.email GIT_CONFIG_VALUE_0=bot@example.com; git " + identityMessage,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "author email") || !strings.Contains(got, "bot@example.com") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestCommitHookRefusesAnAuthorEmailItCannotRead(t *testing.T) {
	repo := identityRepo(t)
	for _, cmd := range []string{
		"git -c user.email=$BOT " + identityMessage,
		"GIT_AUTHOR_EMAIL=$(git config user.email) git " + identityMessage,
		"GIT_AUTHOR_EMAIL=\"$BOT\" git " + identityMessage,
		"GIT_AUTHOR_EMAIL=`git config user.email`; git " + identityMessage,
		"export GIT_AUTHOR_EMAIL=$BOT; git " + identityMessage,
		"git --config-env=user.email=BOT_EMAIL " + identityMessage,
		"git --config-env user.email=BOT_EMAIL " + identityMessage,
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.email git " + identityMessage,
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.email GIT_CONFIG_VALUE_0=$BOT git " + identityMessage,
		"git -c user.email=$(echo bot@example.com) " + identityMessage,
		"git -c user.email=`echo bot@example.com` " + identityMessage,
		"GIT_AUTHOR_EMAIL=`echo bot@example.com` git " + identityMessage,
		"env GIT_AUTHOR_EMAIL=`echo bot@example.com` git " + identityMessage,
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.email GIT_CONFIG_VALUE_0=`echo bot@example.com` git " + identityMessage,
		"git -c author.email=$(echo bot@example.com) " + identityMessage,
		"git -c user.email=bot$(echo @example.com) " + identityMessage,
		"git -c user.email=$(echo $(echo bot@example.com)) " + identityMessage,
		"bash -c 'git -c user.email=$(echo bot@example.com) " + identityMessage + "'",
		"git -c user.email='$x' " + identityMessage,
		"GIT_AUTHOR_EMAIL=$(echo bot@example.com); export GIT_AUTHOR_EMAIL; git " + identityMessage,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "author email") || !strings.Contains(got, "cannot read") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestCommitHookRefusesAnEmptyAuthorEmail(t *testing.T) {
	repo := identityRepo(t)
	for _, cmd := range []string{
		"git -c user.email= " + identityMessage,
		"git -c user.email " + identityMessage,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "author email") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestCommitHookLetsTheRepositorysOwnEmailAndOtherOverridesThrough(t *testing.T) {
	repo := identityRepo(t)
	for _, cmd := range []string{
		"git -c user.email=me@example.com " + identityMessage,
		"git -c user.email=ME@Example.com " + identityMessage,
		"GIT_AUTHOR_EMAIL=me@example.com git " + identityMessage,
		"export GIT_AUTHOR_EMAIL=me@example.com; git " + identityMessage,
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.email GIT_CONFIG_VALUE_0=me@example.com git " + identityMessage,
		"declare -r GIT_AUTHOR_EMAIL=bot@example.com; git " + identityMessage,
		"declare -x GIT_AUTHOR_EMAIL=me@example.com; git " + identityMessage,
		"git -c user.name=Someone -c core.editor=true " + identityMessage,
		"git --config-env=core.editor=EDITOR_CMD " + identityMessage,
		"FOO=1 git " + identityMessage,
		"GIT_COMMITTER_EMAIL=bot@example.com git " + identityMessage,
		"env FOO=1 git " + identityMessage,
		"bash -c 'FOO=1 git " + identityMessage + "'",
		`echo "Risk: none" && git commit -m "feat: a" -m "set GIT_AUTHOR_EMAIL and GIT_DIR in the docs"`,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestCommitHookRefusesACommitUnderGitDirInEveryRepository(t *testing.T) {
	session, scratch := scratchPair(t)
	stage(t, session, "c.go", "package x\n")
	for _, c := range []struct{ cwd, cmd string }{
		{session, "GIT_DIR=" + session + "/.git git " + identityMessage},
		{session, "git --git-dir=" + session + "/.git " + identityMessage},
		{session, "git --git-dir " + session + "/.git " + identityMessage},
		{session, "env GIT_DIR=" + session + "/.git git " + identityMessage},
		{session, "export GIT_DIR=" + session + "/.git; git " + identityMessage},
		{session, "bash -c 'GIT_DIR=" + session + "/.git git " + identityMessage + "'"},
		{session, "GIT_DIR=$X git " + identityMessage},
		{session, "cd " + scratch + " && GIT_DIR=" + session + "/.git GIT_WORK_TREE=" + session + " git " + identityMessage},
		{scratch, "GIT_DIR=" + scratch + "/.git git " + identityMessage},
		{scratch, "git --git-dir=" + scratch + "/.git " + identityMessage},
		{session, "GIT_DIR= git " + identityMessage},
		{session, "declare -x GIT_DIR=.git; git " + identityMessage},
		{session, "GIT_DIR=.git\ngit " + identityMessage},
		{session, "git -C " + session + " --git-dir .git " + identityMessage},
	} {
		if got := runPreToolUseBash(t, c.cwd, c.cmd, ""); !strings.Contains(got, "GIT_DIR") || !strings.Contains(got, "--git-dir") {
			t.Errorf("%s: %q", c.cmd, got)
		}
	}
}

func TestCommitHookLeavesOtherGitDirCommandsAlone(t *testing.T) {
	repo := identityRepo(t)
	for _, cmd := range []string{
		"GIT_DIR=" + repo + "/.git git log --oneline",
		"git --git-dir=" + repo + "/.git status",
		"git -C " + repo + " " + identityMessage,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestCommitHookKeepsRefusingAnotherAuthorsIdentity(t *testing.T) {
	repo := identityRepo(t)
	commitAuthoredBy(t, repo, "Teammate <mate@example.com>", "b.txt", "y\n", "feat: b")
	t.Run("--author", func(t *testing.T) {
		got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit --author "Bot <bot@example.com>" -m "feat: a"`, "")
		if !strings.Contains(got, "--author records the commit as someone else's work") {
			t.Errorf("%q", got)
		}
	})
	t.Run("reuse", func(t *testing.T) {
		got := runPreToolUseBash(t, repo, `git commit -C HEAD`, "")
		if !strings.Contains(got, "copy the author of HEAD, mate@example.com") {
			t.Errorf("%q", got)
		}
	})
	t.Run("amend", func(t *testing.T) {
		got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit --amend -m "feat: a"`, "")
		if !strings.Contains(got, "--amend keeps HEAD's author, mate@example.com") {
			t.Errorf("%q", got)
		}
	})
}
