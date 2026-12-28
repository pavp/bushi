package claude

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// authStack is a branch whose three commits S1, S2 and S3 each change lines of their own in high-risk files that
// main holds, with a passing verdict over all of them. s1 names the first.
type authStack struct {
	t    *testing.T
	repo string
}

func newAuthStack(t *testing.T) authStack {
	t.Helper()
	withBushiConfig(t)
	s := authStack{t, repoOnBranch(t, "feat/x")}
	gitIn(t, s.repo, "switch", "-q", "main")
	for _, name := range []string{"login", "token"} {
		var body strings.Builder
		for i := range 40 {
			fmt.Fprintf(&body, "%s %d\n", name, i+1)
		}
		commitFile(t, s.repo, "internal/auth/"+name+".go", body.String(), "chore: add "+name)
	}
	gitIn(t, s.repo, "switch", "-q", "feat/x")
	gitIn(t, s.repo, "rebase", "-q", "main")
	s.commit("login", 10, "one", "S1")
	gitIn(t, s.repo, "branch", "s1")
	s.commit("token", 10, "two", "S2")
	s.commit("login", 20, "three", "S3")
	s.verdict("main", "HEAD", "pass")
	return s
}

func (s authStack) edit(name string, line int, text string) {
	s.t.Helper()
	path := filepath.Join(s.repo, "internal/auth", name+".go")
	data, err := os.ReadFile(path)
	if err != nil {
		s.t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	lines[line-1] = text
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		s.t.Fatal(err)
	}
	gitIn(s.t, s.repo, "add", "-A")
}

func (s authStack) commit(name string, line int, text, subject string) {
	s.t.Helper()
	s.edit(name, line, text)
	gitIn(s.t, s.repo, "commit", "-q", "-m", subject)
}

func (s authStack) amend(name string, line int, text string) {
	s.t.Helper()
	s.edit(name, line, text)
	gitIn(s.t, s.repo, "commit", "-q", "--amend", "--no-edit")
}

func (s authStack) verdict(base, head, verdict string) {
	s.t.Helper()
	verifierReported(s.t, s.repo, "agent "+base+head+verdict, "Verified: "+shortRef(s.t, s.repo, base)+".."+shortRef(s.t, s.repo, head)+"\nVerdict: "+verdict)
}

func (s authStack) onMain(name string, line int, text string) {
	s.t.Helper()
	gitIn(s.t, s.repo, "switch", "-q", "main")
	s.commit(name, line, text, "main: "+text)
	gitIn(s.t, s.repo, "switch", "-q", "feat/x")
}

// conflicting runs a git command that stops at conflicts, keeps both sides of each and goes on to its end.
func (s authStack) conflicting(args ...string) {
	s.t.Helper()
	run := func(args ...string) error {
		cmd := exec.Command("git", append([]string{"-C", s.repo, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_EDITOR=true")
		return cmd.Run()
	}
	next := map[string][]string{"rebase": {"rebase", "--continue"}, "merge": {"commit", "-q", "--no-edit"}}[args[0]]
	err := run(args...)
	if err == nil {
		s.t.Fatalf("git %v met no conflict", args)
	}
	for tries := 0; err != nil && tries < 5; tries++ {
		for _, path := range strings.Fields(mustGit(s.t, s.repo, "diff", "--name-only", "--diff-filter=U")) {
			data, _ := os.ReadFile(filepath.Join(s.repo, path))
			kept := regexp.MustCompile(`(?m)^(<{7}|={7}|>{7}).*\n`).ReplaceAll(data, nil)
			if err := os.WriteFile(filepath.Join(s.repo, path), kept, 0o644); err != nil {
				s.t.Fatal(err)
			}
		}
		gitIn(s.t, s.repo, "add", "-A")
		err = run(next...)
	}
	if err != nil {
		s.t.Fatalf("git %v never finished: %v", args, err)
	}
}

func TestARewriteAsksOnlyForTheCommitsWhoseOwnLinesChanged(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(s authStack)
		want []string
	}{
		{"rebase, main moved beside the lines", func(s authStack) {
			s.onMain("login", 13, "near")
			gitIn(s.t, s.repo, "rebase", "-q", "main")
		}, nil},
		{"rebase with a conflict on the first commit's line", func(s authStack) {
			s.onMain("login", 10, "clash")
			s.conflicting("rebase", "main")
		}, []string{"S1"}},
		{"the base merged in cleanly", func(s authStack) {
			s.onMain("login", 13, "near")
			gitIn(s.t, s.repo, "merge", "-q", "--no-edit", "main")
		}, nil},
		{"the base merged in with a conflict", func(s authStack) {
			s.onMain("login", 10, "clash")
			s.conflicting("merge", "--no-edit", "main")
		}, []string{"Merge branch 'main' into feat/x"}},
		{"that merge passed, then replayed on a base that moved", func(s authStack) {
			s.onMain("login", 10, "clash")
			s.conflicting("merge", "-m", "resolved", "main")
			s.verdict("main", "HEAD", "pass")
			gitIn(s.t, s.repo, "commit", "-q", "--amend", "-m", "resolved again")
		}, nil},
		{"that merge passed, then its resolution amended", func(s authStack) {
			s.onMain("login", 10, "clash")
			s.conflicting("merge", "-m", "resolved", "main")
			s.verdict("main", "HEAD", "pass")
			s.amend("login", 10, "other")
		}, []string{"resolved"}},
		{"first branch amended, the rest restacked on it", func(s authStack) {
			old := fullRef(s.t, s.repo, "s1")
			gitIn(s.t, s.repo, "switch", "-q", "s1")
			s.amend("login", 10, "one, reviewed")
			gitIn(s.t, s.repo, "rebase", "-q", "--onto", "s1", old, "feat/x")
		}, []string{"S1"}},
		{"last commit amended", func(s authStack) { s.amend("login", 20, "three, reviewed") }, []string{"S3"}},
		{"new high-risk commit after a rebase", func(s authStack) {
			s.onMain("login", 13, "near")
			gitIn(s.t, s.repo, "rebase", "-q", "main")
			s.commit("token", 30, "new", "NEW")
		}, []string{"NEW"}},
		{"new commit that adds a passed commit's line elsewhere", func(s authStack) {
			s.commit("token", 30, "token 10", "PREP")
			s.verdict("HEAD^", "HEAD", "pass")
			s.onMain("login", 13, "near")
			gitIn(s.t, s.repo, "rebase", "-q", "main")
			s.commit("token", 30, "two", "NEW")
		}, []string{"NEW"}},
		{"blocked, fixed on top, passed, rebased twice", func(s authStack) {
			s.commit("token", 20, "bad", "BAD")
			s.verdict("HEAD^", "HEAD", "blocked")
			s.commit("token", 20, "good", "FIX")
			s.verdict("HEAD~2", "HEAD", "pass")
			for _, line := range []int{17, 23} {
				s.onMain("token", line, "near")
				gitIn(s.t, s.repo, "rebase", "-q", "main")
			}
		}, nil},
		{"blocked, then passed as it is, then rebased", func(s authStack) {
			s.commit("token", 20, "doubtful", "DOUBT")
			s.verdict("HEAD^", "HEAD", "blocked")
			s.verdict("HEAD^", "HEAD", "pass")
			s.onMain("token", 23, "near")
			gitIn(s.t, s.repo, "rebase", "-q", "main")
		}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newAuthStack(t)
			c.do(s)
			got := unverifiedProblem(s.repo, "HEAD")
			var asked []string
			for _, m := range regexp.MustCompile(`(?m)^  - [0-9a-f]+ (.*) \(item`).FindAllStringSubmatch(got, -1) {
				asked = append(asked, m[1])
			}
			if strings.Join(asked, "; ") != strings.Join(c.want, "; ") || c.want == nil && got != "" {
				t.Errorf("asks for %q, want %q\n%s", asked, c.want, got)
			}
		})
	}
}
