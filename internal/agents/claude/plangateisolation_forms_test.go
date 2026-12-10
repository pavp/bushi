package claude

import (
	"os"
	"strings"
	"testing"
)

func TestCommitFormsMatchThePlanStateRule(t *testing.T) {
	type tc struct {
		name   string
		mk     func(repo string) (cwd, dir, cmd string)
		refuse bool
	}
	m := ` commit -m "feat: x"; echo "Risk: none"`
	cases := []tc{
		{"nocwd cd abs", func(r string) (string, string, string) { return "", t.TempDir(), "cd " + r + " && git" + m }, true},
		{"nocwd env -C abs", func(r string) (string, string, string) { return "", t.TempDir(), "env -C " + r + " git" + m }, true},
		{"nocwd bash -c cd abs", func(r string) (string, string, string) {
			return "", t.TempDir(), "bash -c 'cd " + r + " && git" + m + "'"
		}, true},
		{"nocwd bare", func(r string) (string, string, string) { return "", r, "git" + m }, false},
		{"nocwd env -C .", func(r string) (string, string, string) { return "", r, "env -C . git" + m }, false},
		{"nocwd bash -c bare", func(r string) (string, string, string) { return "", r, "bash -c 'git" + m + "'" }, false},
		{"nocwd git-dir abs", func(r string) (string, string, string) {
			return "", r, "git --git-dir=" + r + "/.git --work-tree=" + r + m
		}, false},
		{"nocwd cd ..", func(r string) (string, string, string) { return "", r + "/sub", "cd .. && git" + m }, false},
		{"nocwd -C rel name", func(r string) (string, string, string) {
			return "", r + "/..", "git -C " + r[strings.LastIndex(r, "/")+1:] + m
		}, false},
		{"nocwd cd ~", func(r string) (string, string, string) { return "", r, "cd ~ && cd " + r + " && git" + m }, true},
		{"cwd cd sub", func(r string) (string, string, string) { return r, t.TempDir(), "cd sub && git" + m }, true},
		{"cwd -C .", func(r string) (string, string, string) { return r, t.TempDir(), "git -C ." + m }, true},
		{"cwd env bash", func(r string) (string, string, string) { return r, t.TempDir(), "env FOO=1 bash -c 'git" + m + "'" }, true},
		{"cwd sub, -C ..", func(r string) (string, string, string) { return r + "/sub", t.TempDir(), "git -C .." + m }, true},
	}
	for _, c := range cases {
		repo, doc := grownApprovedRepo(t)
		os.MkdirAll(repo+"/sub", 0o755)
		stage(t, repo, "sub/keep.txt", "k\n")
		cwd, dir, cmd := c.mk(repo)
		out, changed := commitHookRun(t, cwd, dir, cmd, repo, doc)
		refused := strings.Contains(out, "changed since the user approved it")
		t.Logf("%-22s refused=%v changed=%v", c.name, refused, changed)
		if refused != c.refuse {
			t.Errorf("%s: refused=%v want %v; out=%q", c.name, refused, c.refuse, out)
		}
		if !c.refuse && changed {
			t.Errorf("%s: state changed", c.name)
		}
	}
}
