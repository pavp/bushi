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
	t     *testing.T
	repo  string
	clock *int
}

func newAuthStack(t *testing.T) authStack {
	t.Helper()
	withBushiConfig(t)
	clock := 1790000000
	s := authStack{t, repoOnBranch(t, "feat/x"), &clock}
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

// commit gives each commit its own second, as work done between two verdicts has.
func (s authStack) commit(name string, line int, text, subject string) {
	s.t.Helper()
	*s.clock++
	s.t.Setenv("GIT_AUTHOR_DATE", fmt.Sprintf("%d +0000", *s.clock))
	defer os.Unsetenv("GIT_AUTHOR_DATE")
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

// squash commits what the working tree holds over base as one commit.
func (s authStack) squash(base, subject string) {
	s.t.Helper()
	gitIn(s.t, s.repo, "reset", "-q", "--soft", base)
	gitIn(s.t, s.repo, "commit", "-q", "-m", subject)
}

// fold moves the last commit, fix, into the commit named into.
func (s authStack) fold(fix, into string) {
	s.t.Helper()
	gitIn(s.t, s.repo, "commit", "-q", "--amend", "-m", "fixup! "+into)
	cmd := exec.Command("git", "-C", s.repo, "-c", "user.email=t@e", "-c", "user.name=t", "rebase", "-q", "-i", "--autosquash", "main")
	cmd.Env = append(os.Environ(), "GIT_SEQUENCE_EDITOR=true")
	if out, err := cmd.CombinedOutput(); err != nil {
		s.t.Fatalf("folding %s: %v %s", fix, err, out)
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
		{"squashed into one", func(s authStack) { s.squash("main", "ALL") }, nil},
		{"squashed into one after the base moved beside the lines", func(s authStack) {
			s.onMain("login", 13, "near")
			gitIn(s.t, s.repo, "rebase", "-q", "main")
			s.squash("main", "ALL")
		}, nil},
		{"squashed, then a new high-risk commit", func(s authStack) {
			s.squash("main", "ALL")
			s.commit("token", 30, "new", "NEW")
		}, []string{"NEW"}},
		{"squashed twice, with a commit passed in between", func(s authStack) {
			s.squash("main", "ALL")
			s.commit("token", 30, "new", "NEW")
			s.verdict("HEAD^", "HEAD", "pass")
			s.squash("main", "ALL AGAIN")
		}, nil},
		{"squashed with one more change inside", func(s authStack) {
			s.edit("token", 30, "hidden")
			s.squash("main", "ALL")
		}, []string{"ALL"}},
		{"a commit split in two", func(s authStack) {
			s.commit("token", 20, "four", "S4")
			s.edit("login", 30, "five")
			gitIn(s.t, s.repo, "commit", "-q", "--amend", "--no-edit")
			s.verdict("HEAD^", "HEAD", "pass")
			gitIn(s.t, s.repo, "reset", "-q", "HEAD^")
			gitIn(s.t, s.repo, "add", "internal/auth/login.go")
			gitIn(s.t, s.repo, "commit", "-q", "-m", "S4 login")
			gitIn(s.t, s.repo, "add", "-A")
			gitIn(s.t, s.repo, "commit", "-q", "-m", "S4 token")
		}, nil},
		{"a passed fix folded into the commit it fixes", func(s authStack) {
			s.commit("login", 10, "one, fixed", "FIX")
			s.verdict("HEAD^", "HEAD", "pass")
			s.fold("FIX", "S1")
		}, nil},
		{"a blocked commit's passed fix folded into it", func(s authStack) {
			s.commit("token", 20, "bad", "BAD")
			s.verdict("HEAD^", "HEAD", "blocked")
			s.commit("token", 20, "good", "FIX")
			s.verdict("HEAD~2", "HEAD", "pass")
			s.fold("FIX", "BAD")
		}, nil},
		{"a passed commit reverted and brought back", func(s authStack) {
			gitIn(s.t, s.repo, "revert", "--no-edit", "HEAD")
			gitIn(s.t, s.repo, "revert", "--no-edit", "HEAD")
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

func TestABlockedCommitIsNeverHiddenByEqualContent(t *testing.T) {
	block := func(s authStack) {
		s.commit("token", 20, "bad", "BAD")
		s.verdict("HEAD^", "HEAD", "blocked")
		s.commit("token", 20, "good", "FIX")
		s.verdict("HEAD~2", "HEAD", "pass")
	}
	for name, do := range map[string]func(s authStack){
		"the fix dropped":                    func(s authStack) { gitIn(s.t, s.repo, "reset", "-q", "--hard", "HEAD^") },
		"seen from a branch below the fix":   func(s authStack) { gitIn(s.t, s.repo, "switch", "-q", "-c", "below", "HEAD^") },
		"the fix dropped, the rest squashed": func(s authStack) { gitIn(s.t, s.repo, "reset", "-q", "--hard", "HEAD^"); s.squash("main", "ALL") },
		"below the fix, squashed": func(s authStack) {
			gitIn(s.t, s.repo, "switch", "-q", "-c", "below", "HEAD^")
			s.squash("main", "ALL")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newAuthStack(t)
			block(s)
			do(s)
			if got := unverifiedProblem(s.repo, "HEAD"); !strings.Contains(got, "blocker found") && !strings.Contains(got, " ALL (item 2)") {
				t.Errorf("problem = %q", got)
			}
		})
	}
}

func TestAVerificationNamesEachChangedCommitWithTheVersionThatPassed(t *testing.T) {
	s := newAuthStack(t)
	was1, was3 := shortRef(t, s.repo, "s1"), shortHead(t, s.repo)
	old := fullRef(t, s.repo, "s1")
	gitIn(t, s.repo, "switch", "-q", "s1")
	s.amend("login", 10, "one, reviewed")
	gitIn(t, s.repo, "rebase", "-q", "--onto", "s1", old, "feat/x")
	s.amend("login", 20, "three, reviewed")
	s.commit("token", 30, "new", "NEW")
	s1, s3, last, main := shortRef(t, s.repo, "s1"), shortRef(t, s.repo, "HEAD^"), shortHead(t, s.repo), shortRef(t, s.repo, "main")
	lines := func(prefix string, all ...string) string {
		return prefix + strings.Join(all, "\n"+prefix) + "\n"
	}
	first := s1 + " S1 (item 2), changed since " + was1 + ", which passed"
	third := s3 + " S3 (item 2), changed since " + was3 + ", which passed"
	fresh := last + " NEW (item 2)"
	report := func() string {
		t.Helper()
		got, err := UnverifiedReport(s.repo)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if want := "baseline " + main + "\n" + lines("", first, third, fresh); report() != want {
		t.Errorf("report = %q, want %q", report(), want)
	}
	if got := unverifiedProblem(s.repo, "HEAD"); !strings.Contains(got, lines("  - ", first, third, fresh)+"Its range: baseline "+main+", HEAD "+last+".\n") {
		t.Errorf("refusal = %q", got)
	}
	s.verdict("HEAD~2", "HEAD", "pass")
	if want := "baseline " + main + "\n" + lines("", first); report() != want {
		t.Errorf("after a pass above the first commit: report = %q, want %q", report(), want)
	}
	s.verdict("main", "s1", "pass")
	if got := report(); !strings.HasPrefix(got, "no unverified high-risk commits") {
		t.Errorf("after both passes: report = %q", got)
	}
	s.amend("token", 30, "newer")
	if want := "baseline " + shortRef(t, s.repo, "HEAD^") + "\n" + shortHead(t, s.repo) + " NEW (item 2), changed since " + last + ", which passed\n"; report() != want {
		t.Errorf("after amending the last commit: report = %q, want %q", report(), want)
	}
}

func TestTheReminderAtTheEndOfATurnNamesTheRange(t *testing.T) {
	s := newAuthStack(t)
	was, base := shortHead(t, s.repo), shortRef(t, s.repo, "HEAD^")
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": s.repo, "source": "startup"})
	s.amend("login", 20, "three, reviewed")
	ownWork(t, s.repo, "s1")
	got := runStop(t, map[string]any{"session_id": "s1", "cwd": s.repo, "last_assistant_message": "Done.\n\nRisk: security [R2] (auth)"}).Reason
	want := " S3 (item 2), changed since " + was + ", which passed\nIts range: baseline " + base + ", HEAD " + shortHead(t, s.repo) + "."
	if !strings.Contains(got, want) {
		t.Errorf("reminder = %q, want it to contain %q", got, want)
	}
}

func TestWhatRepeatsPassedLinesIsStillAskedFor(t *testing.T) {
	// guard puts one line in two places of token.go on main and removes the first on a branch that passes.
	guard := func(s authStack) {
		gitIn(s.t, s.repo, "switch", "-q", "main")
		s.commit("token", 20, "check", "main: check 20")
		s.commit("token", 30, "check", "main: check 30")
		gitIn(s.t, s.repo, "switch", "-q", "-c", "a")
		s.commit("token", 20, "open", "A")
		s.verdict("main", "HEAD", "pass")
	}
	for _, c := range []struct {
		name, want string
		do         func(s authStack)
	}{
		{"a passed change squash-merged, then repeated elsewhere", " NEW (item 2)", func(s authStack) {
			guard(s)
			gitIn(s.t, s.repo, "switch", "-q", "main")
			gitIn(s.t, s.repo, "merge", "-q", "--squash", "a")
			gitIn(s.t, s.repo, "commit", "-q", "-m", "A (#1)")
			gitIn(s.t, s.repo, "switch", "-q", "-c", "b")
			s.commit("token", 30, "open", "NEW")
		}},
		{"a passed change still open, repeated elsewhere", " NEW (item 2)", func(s authStack) {
			guard(s)
			gitIn(s.t, s.repo, "switch", "-q", "-c", "b", "main")
			s.commit("token", 30, "open", "NEW")
		}},
		{"a passed commit amended, its old change made elsewhere", " NEW (item 2)", func(s authStack) {
			guard(s)
			s.amend("token", 20, "half open")
			s.commit("token", 30, "open", "NEW")
		}},
		{"a pass on a lower branch after a block on the top", "blocker found", func(s authStack) {
			s.verdict("main", "HEAD", "blocked")
			s.verdict("main", "s1", "pass")
		}},
		{"the same after a rebase between both", "blocker found", func(s authStack) {
			s.verdict("main", "HEAD", "blocked")
			s.onMain("login", 13, "near")
			gitIn(s.t, s.repo, "rebase", "-q", "--update-refs", "main")
			s.verdict("main", "s1", "pass")
		}},
		{"landed work reverted from an old base", ` Revert "S3" (item 2)`, func(s authStack) {
			base := fullRef(s.t, s.repo, "main")
			gitIn(s.t, s.repo, "switch", "-q", "main")
			gitIn(s.t, s.repo, "merge", "-q", "--ff-only", "feat/x")
			gitIn(s.t, s.repo, "switch", "-q", "-c", "undo")
			writeFile(s.t, s.repo, ".bushi/tasks/undo.md", "---\ntask: undo\nbranch: undo\nbase: main\nbase-commit: "+base+"\n---\n")
			gitIn(s.t, s.repo, "revert", "--no-edit", "HEAD")
		}},
		{"work landed on origin alone, reverted", ` Revert "S3" (item 2)`, func(s authStack) {
			gitIn(s.t, s.repo, "update-ref", "refs/remotes/origin/main", "feat/x")
			gitIn(s.t, s.repo, "switch", "-q", "--no-track", "-c", "undo", "origin/main")
			gitIn(s.t, s.repo, "revert", "--no-edit", "HEAD")
		}},
		{"work landed on origin alone, reverted while the local base went its own way", ` Revert "S3" (item 2)`, func(s authStack) {
			gitIn(s.t, s.repo, "update-ref", "refs/remotes/origin/main", "feat/x")
			s.onMain("login", 30, "local")
			gitIn(s.t, s.repo, "switch", "-q", "--no-track", "-c", "undo", "origin/main")
			gitIn(s.t, s.repo, "revert", "--no-edit", "HEAD")
		}},
		{"work squash-merged on origin alone, undone by hand", " UNDO (item 2)", func(s authStack) {
			gitIn(s.t, s.repo, "switch", "-q", "-c", "landed")
			s.squash("main", "ALL (#1)")
			gitIn(s.t, s.repo, "update-ref", "refs/remotes/origin/main", "HEAD")
			gitIn(s.t, s.repo, "switch", "-q", "--no-track", "-c", "undo", "origin/main")
			s.commit("login", 20, "login 20", "UNDO")
		}},
		{"a teammate's commit squashed with passed ones", " ALL (item 2)", func(s authStack) {
			s.edit("token", 30, "mate")
			gitIn(s.t, s.repo, "commit", "-q", "--author", "m <m@x>", "-m", "MATE")
			s.commit("login", 30, "mine", "S4")
			s.verdict("HEAD^", "HEAD", "pass")
			s.squash("main", "ALL")
		}},
		{"a passed stack blocked as a squash, then split again", " (item 2)", func(s authStack) {
			gitIn(s.t, s.repo, "switch", "-q", "-c", "one")
			s.squash("main", "ALL")
			s.verdict("main", "HEAD", "blocked")
			gitIn(s.t, s.repo, "switch", "-q", "-c", "again")
			gitIn(s.t, s.repo, "reset", "-q", "main")
			gitIn(s.t, s.repo, "add", "internal/auth/login.go")
			gitIn(s.t, s.repo, "commit", "-q", "-m", "login")
			gitIn(s.t, s.repo, "add", "internal/auth/token.go")
			gitIn(s.t, s.repo, "commit", "-q", "-m", "token")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newAuthStack(t)
			gitIn(t, s.repo, "config", "user.email", "t@e")
			c.do(s)
			if got := unverifiedProblem(s.repo, "HEAD"); !strings.Contains(got, c.want) {
				t.Errorf("problem = %q, want it to contain %q", got, c.want)
			}
		})
	}
}

func TestAForkBehindUpstreamAsksForTheRevertOfWhatLandedThere(t *testing.T) {
	fork := func(t *testing.T) authStack {
		s := newAuthStack(t)
		gitIn(t, s.repo, "config", "user.email", "t@e")
		gitIn(t, s.repo, "update-ref", "refs/remotes/origin/main", "main")
		return s
	}
	publish := []string{"git push origin HEAD:main", "gh pr merge"}
	for _, c := range []struct {
		name, want string
		do         func(s authStack)
	}{
		{"landed as it was", ` Revert "S3" (item 2)`, func(s authStack) {
			gitIn(s.t, s.repo, "update-ref", "refs/remotes/upstream/main", "feat/x")
			gitIn(s.t, s.repo, "switch", "-q", "--no-track", "-c", "undo", "upstream/main")
			gitIn(s.t, s.repo, "revert", "--no-edit", "HEAD")
		}},
		{"landed as a squash", " UNDO (item 2)", func(s authStack) {
			gitIn(s.t, s.repo, "switch", "-q", "-c", "landed")
			s.squash("main", "ALL (#1)")
			gitIn(s.t, s.repo, "update-ref", "refs/remotes/upstream/main", "HEAD")
			gitIn(s.t, s.repo, "switch", "-q", "--no-track", "-c", "undo", "upstream/main")
			s.commit("login", 20, "login 20", "UNDO")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := fork(t)
			c.do(s)
			for _, cmd := range publish {
				if got := runPreToolUseBash(t, s.repo, cmd, ""); !strings.Contains(got, c.want) {
					t.Errorf("%s = %q, want it to contain %q", cmd, got, c.want)
				}
			}
		})
	}
	quiet := func(t *testing.T, s authStack, cmds ...string) {
		t.Helper()
		for _, cmd := range cmds {
			if got := runPreToolUseBash(t, s.repo, cmd, ""); got != "" {
				t.Errorf("%s = %q, want nothing", cmd, got)
			}
		}
	}
	t.Run("passed work squashed is still not asked for", func(t *testing.T) {
		s := fork(t)
		gitIn(t, s.repo, "update-ref", "refs/remotes/upstream/main", "main")
		s.squash("main", "ALL")
		quiet(t, s, publish...)
	})
	t.Run("passed work squash-merged on upstream is not asked for from the next branch", func(t *testing.T) {
		s := fork(t)
		gitIn(t, s.repo, "switch", "-q", "-c", "landed")
		s.squash("main", "ALL (#1)")
		gitIn(t, s.repo, "update-ref", "refs/remotes/upstream/main", "HEAD")
		quiet(t, s, "git push origin upstream/main:main")
		gitIn(t, s.repo, "switch", "-q", "--no-track", "-c", "next", "upstream/main")
		commitFile(t, s.repo, "README.md", "next\n", "docs: next")
		quiet(t, s, publish...)
		s.commit("token", 30, "four", "S4")
		s.verdict("HEAD^", "HEAD", "pass")
		quiet(t, s, publish...)
		s.commit("token", 35, "five", "S5")
		for _, cmd := range publish {
			if got := runPreToolUseBash(t, s.repo, cmd, ""); !strings.Contains(got, " S5 (item 2)") || strings.Contains(got, " ALL (#1)") {
				t.Errorf("%s = %q, want S5 alone", cmd, got)
			}
		}
	})
}
