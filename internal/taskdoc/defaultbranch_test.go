package taskdoc

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestDefaultBranchIsUnknownUnlessTheRepositoryNamesIt(t *testing.T) {
	for _, c := range []struct {
		name, want string
		local      []string
		origin     []string
		git        []string
	}{
		{name: "origin/HEAD", want: "trunk", local: []string{"main"}, origin: []string{"main", "trunk"}, git: []string{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk"}},
		{name: "origin/HEAD naming a branch that is gone", want: "main", local: []string{"main", "x"}, origin: []string{"x", "y"}, git: []string{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/gone"}},
		{name: "local master", want: "master", local: []string{"master", "x"}},
		{name: "main on origin alone", want: "main", local: []string{"x", "y"}, origin: []string{"main", "z"}},
		{name: "init.defaultBranch", want: "trunk", local: []string{"trunk", "x"}, git: []string{"config", "init.defaultBranch", "trunk"}},
		{name: "init.defaultBranch without its branch", want: "", local: []string{"dev", "x"}, git: []string{"config", "init.defaultBranch", "trunk"}},
		{name: "the only branch", want: "trunk", local: []string{"trunk"}},
		{name: "origin's only branch", want: "trunk", local: []string{"x", "y"}, origin: []string{"trunk"}},
		{name: "one local branch and several on origin", want: "", local: []string{"x"}, origin: []string{"develop", "x"}},
		{name: "several branches", want: "", local: []string{"develop", "x"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := gitRepo(t)
			gitIn(t, dir, "config", "init.defaultBranch", "none")
			gitIn(t, dir, "checkout", "-q", "-b", c.local[0])
			gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "init")
			for _, b := range c.local[1:] {
				gitIn(t, dir, "branch", b)
			}
			for _, b := range c.origin {
				gitIn(t, dir, "update-ref", "refs/remotes/origin/"+b, "HEAD")
			}
			if c.git != nil {
				gitIn(t, dir, c.git...)
			}
			if got := DefaultBranch(dir); got != c.want {
				t.Errorf("DefaultBranch = %q, want %q", got, c.want)
			}
		})
	}
}

func TestRemoteDefaultBranchIsTheOneOriginNamesNow(t *testing.T) {
	dir, remote := committedRepo(t), t.TempDir()
	if got, err := RemoteDefaultBranch(dir, time.Minute); err == nil {
		t.Errorf("without origin = %q, want an error", got)
	}
	gitIn(t, remote, "init", "-q", "--bare", "-b", "team/trunk")
	gitIn(t, dir, "remote", "add", "origin", remote)
	gitIn(t, dir, "push", "-q", "origin", "main:team/trunk", "main")
	if got, err := RemoteDefaultBranch(dir, time.Minute); got != "team/trunk" || err != nil {
		t.Errorf("RemoteDefaultBranch = %q, %v; want team/trunk", got, err)
	}
}

func TestNewLeavesAnUnknownBaseEmpty(t *testing.T) {
	dir := gitRepo(t)
	gitIn(t, dir, "config", "init.defaultBranch", "none")
	gitIn(t, dir, "checkout", "-q", "-b", "develop")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "init")
	gitIn(t, dir, "switch", "-q", "-c", "feat/demo")
	path, err := New(NewOptions{Repo: dir, Name: "demo", Budget: 400, BudgetSource: "default", Today: "2026-11-28"})
	if err != nil {
		t.Fatal(err)
	}
	results, err := CheckDir(strings.TrimSuffix(path, "/demo.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(results[path].Errors); !strings.Contains(got, "write the branch the feature branch starts from") {
		t.Errorf("errors = %q, want the base asked for", got)
	}
}
