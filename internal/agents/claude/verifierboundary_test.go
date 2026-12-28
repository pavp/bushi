package claude

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// passClears records a pass over the note's range and checks the publish guard is lifted.
func passClears(t *testing.T, repo, baseline string) {
	t.Helper()
	verifierReported(t, repo, "agent_9", "Verified: "+baseline+".."+shortHead(t, repo)+"\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("after a pass over the note's range: problem = %q", got)
	}
	if push := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); strings.Contains(push, "unverified") || strings.Contains(push, "blocker") {
		t.Errorf("push after pass = %q", push)
	}
}

// Five verified commits; rewritten with b and d changed; a, c, e carried.
func TestInterleavedCarriedAndChanged(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortHead(t, repo)
	var olds []string
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		commitFile(t, repo, "internal/auth/"+n+".go", "package auth\n", "feat(auth): add "+n+authRisk)
		olds = append(olds, fullRef(t, repo, "HEAD"))
	}
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "docs/x.md", "x\n", "docs: x")
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "reset", "-q", "--hard", "main")
	var aNew, bNew string
	for i, n := range []string{"a", "b", "c", "d", "e"} {
		if n == "b" || n == "d" {
			commitFile(t, repo, "internal/auth/"+n+".go", "package auth\n\nvar v = 9\n", "feat(auth): add "+n+authRisk)
		} else {
			gitIn(t, repo, "cherry-pick", olds[i])
		}
		if n == "a" {
			aNew = shortHead(t, repo)
		}
		if n == "b" {
			bNew = shortHead(t, repo)
		}
	}
	commitFile(t, repo, "internal/auth/f.go", "package auth\n", "feat(auth): add f"+authRisk)
	baseline := noteBaseline(t, repo)
	if isAncestor(repo, bNew, baseline) {
		t.Errorf("baseline %s at or above changed b %s", baseline, bNew)
	}
	if baseline != aNew {
		t.Errorf("baseline %s, want newest carried with nothing counted below: %s", baseline, aNew)
	}
	passClears(t, repo, baseline)
}

// A changed bottom commit keeps the baseline at the base even though everything above it carries.
func TestChangedBottomCommit(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortHead(t, repo)
	var olds []string
	for _, n := range []string{"a", "b", "c"} {
		commitFile(t, repo, "internal/auth/"+n+".go", "package auth\n", "feat(auth): add "+n+authRisk)
		olds = append(olds, fullRef(t, repo, "HEAD"))
	}
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "docs/x.md", "x\n", "docs: x")
	mainHead := shortHead(t, repo)
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "reset", "-q", "--hard", "main")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n\nvar v = 9\n", "feat(auth): add a"+authRisk)
	aNew := shortHead(t, repo)
	gitIn(t, repo, "cherry-pick", olds[1])
	gitIn(t, repo, "cherry-pick", olds[2])
	commitFile(t, repo, "internal/auth/f.go", "package auth\n", "feat(auth): add f"+authRisk)
	baseline := noteBaseline(t, repo)
	if isAncestor(repo, aNew, baseline) {
		t.Errorf("baseline %s at or above changed a %s (main %s)", baseline, aNew, mainHead)
	}
	passClears(t, repo, baseline)
}

// A pure rebase then one new commit: the baseline moves to the newest carried commit.
func TestPureRebaseMovesToNewestCarried(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortHead(t, repo)
	for _, n := range []string{"a", "b", "c"} {
		commitFile(t, repo, "internal/auth/"+n+".go", "package auth\n", "feat(auth): add "+n+authRisk)
	}
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	rebaseOntoNewMain(t, repo)
	top := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/f.go", "package auth\n", "feat(auth): add f"+authRisk)
	if got := noteBaseline(t, repo); got != top {
		t.Errorf("baseline %s, want newest carried %s", got, top)
	}
	passClears(t, repo, top)
}

// cherryPickAt cherry-picks sha with its committer date shifted by shift seconds: with 0 and the same parent the
// pick is sha itself, as a cherry-pick made within the second of the original is.
func cherryPickAt(t *testing.T, repo, sha string, shift int64) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%ct %cd", "--date=format:%z", sha).Output()
	if err != nil {
		t.Fatal(err)
	}
	at, zone, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	secs, _ := strconv.ParseInt(at, 10, 64)
	cmd := exec.Command("git", "-C", repo, "-c", "user.email=t@e", "-c", "user.name=t", "cherry-pick", sha)
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+strconv.FormatInt(secs+shift, 10)+" "+zone)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cherry-pick %s: %v %s", sha, err, out)
	}
	return fullRef(t, repo, "HEAD")
}

func commitSubject(t *testing.T, repo, sha string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%s", sha).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// Two cherry-picks of commits verified elsewhere, interleaved with unverified work; a pick onto the original's
// parent within the same second is the original commit itself, whose head the branch then holds.
func TestInterleavedCherryPicks(t *testing.T) {
	for _, mode := range []struct {
		name  string
		shift int64
	}{{"same commit", 0}, {"rewritten", 86400}} {
		for _, order := range []string{"u1,v1,u2,v2", "v1,u1,v2", "v1,v2,u1"} {
			t.Run(mode.name+"/"+order, func(t *testing.T) {
				withBushiConfig(t)
				repo := repoOnBranch(t, "feat/x")
				fbase := shortHead(t, repo)
				gitIn(t, repo, "switch", "-q", "-c", "other")
				obase := shortHead(t, repo)
				commitFile(t, repo, "internal/auth/v1.go", "package auth\n", "feat(auth): add v1"+authRisk)
				v1 := fullRef(t, repo, "HEAD")
				commitFile(t, repo, "internal/auth/v2.go", "package auth\n", "feat(auth): add v2"+authRisk)
				v2 := fullRef(t, repo, "HEAD")
				verifierReported(t, repo, "agent_1", "Verified: "+obase+".."+shortHead(t, repo)+"\nVerdict: pass")
				gitIn(t, repo, "switch", "-q", "feat/x")
				pick := func(orig string) {
					parent := fullRef(t, repo, "HEAD")
					got := cherryPickAt(t, repo, orig, mode.shift)
					if parent == fullRef(t, repo, orig+"^") && (got == orig) != (mode.shift == 0) {
						t.Fatalf("pick of %s with shift %d gave %s", orig, mode.shift, got)
					}
				}
				firstU := ""
				lastCarriedBelowU := fbase
				for _, s := range strings.Split(order, ",") {
					switch s {
					case "v1":
						pick(v1)
					case "v2":
						pick(v2)
					default:
						commitFile(t, repo, "internal/auth/"+s+".go", "package auth\n", "feat(auth): add "+s+authRisk)
					}
					if s[0] == 'u' && firstU == "" {
						firstU = shortHead(t, repo)
					}
					if s[0] == 'v' && firstU == "" {
						lastCarriedBelowU = shortHead(t, repo)
					}
				}
				commitFile(t, repo, "internal/auth/d.go", "package auth\n", "feat(auth): add d"+authRisk)
				baseline := noteBaseline(t, repo)
				if isAncestor(repo, firstU, baseline) {
					t.Errorf("baseline %s (%s) at or above unverified %s (%s)", baseline, commitSubject(t, repo, baseline), firstU, commitSubject(t, repo, firstU))
				}
				if baseline != lastCarriedBelowU {
					t.Errorf("baseline %s (%s), want %s (%s)", baseline, commitSubject(t, repo, baseline), lastCarriedBelowU, commitSubject(t, repo, lastCarriedBelowU))
				}
				passClears(t, repo, baseline)
			})
		}
	}
}

// A passing head already in the branch above the carried commits stays the boundary.
func TestPassingHeadAboveCarried(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add a"+authRisk)
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	rebaseOntoNewMain(t, repo)
	aNew := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/c.go", "package auth\n", "feat(auth): add c"+authRisk)
	c := shortHead(t, repo)
	verifierReported(t, repo, "agent_2", "Verified: "+aNew+".."+c+"\nVerdict: pass")
	commitFile(t, repo, "internal/auth/d.go", "package auth\n", "feat(auth): add d"+authRisk)
	if got := noteBaseline(t, repo); got != c {
		t.Errorf("baseline %s, want passing head %s", got, c)
	}
}

// Git errors keep the boundary in place.
func TestCarriedBoundaryGitErrors(t *testing.T) {
	if got := carriedBoundary(t.TempDir(), "abc123", []string{"def456"}, map[string]bool{}); got != "abc123" {
		t.Errorf("not a repo: %q", got)
	}
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := fullRef(t, repo, "HEAD")
	if got := carriedBoundary(repo, base, []string{"0123456789012345678901234567890123456789"}, map[string]bool{}); got != base {
		t.Errorf("missing object: %q", got)
	}
	if got := carriedBoundary(repo, "nosuchref", []string{base}, map[string]bool{}); got != "nosuchref" {
		t.Errorf("bad boundary: %q", got)
	}
}

// other builds branch other from at with v1, v2, records a pass over base..v2, and returns to feat/x.
func other(t *testing.T, repo, at, base string) (v1, v2 string) {
	t.Helper()
	gitIn(t, repo, "switch", "-q", "-c", "other", at)
	commitFile(t, repo, "internal/auth/v1.go", "package auth\n", "feat(auth): add v1"+authRisk)
	v1 = fullRef(t, repo, "HEAD")
	commitFile(t, repo, "internal/auth/v2.go", "package auth\n", "feat(auth): add v2"+authRisk)
	v2 = fullRef(t, repo, "HEAD")
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	gitIn(t, repo, "switch", "-q", "feat/x")
	return
}

// An uncovered own commit on the first-parent line, then a merge bringing in literal v1 (verdict head v2 off ref).
func TestMergeLiteralBesideUncovered(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	fbase := fullRef(t, repo, "HEAD")
	v1, _ := other(t, repo, fbase, shortHead(t, repo))
	commitFile(t, repo, "internal/auth/u.go", "package auth\n", "feat(auth): add u"+authRisk)
	u := shortHead(t, repo)
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "merge v1", v1)
	commitFile(t, repo, "internal/auth/d.go", "package auth\n", "feat(auth): add d"+authRisk)
	b := noteBaseline(t, repo)
	t.Logf("baseline %s v1 %s u %s", b, v1[:7], u)
	if isAncestor(repo, u, b) {
		t.Errorf("baseline %s at or above uncovered %s", b, u)
	}
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, u) {
		t.Errorf("guard does not list u: %q", got)
	}
	passClears(t, repo, b)
}

// other branches from the uncovered u and its verdict starts above u; ref takes literal v1 (ff and merge).
func TestLiteralAboveUncovered(t *testing.T) {
	for _, how := range []string{"ff", "merge"} {
		t.Run(how, func(t *testing.T) {
			withBushiConfig(t)
			repo := repoOnBranch(t, "feat/x")
			commitFile(t, repo, "internal/auth/u.go", "package auth\n", "feat(auth): add u"+authRisk)
			u := shortHead(t, repo)
			v1, _ := other(t, repo, fullRef(t, repo, "HEAD"), u)
			if how == "ff" {
				gitIn(t, repo, "merge", "-q", "--ff-only", v1)
			} else {
				commitFile(t, repo, "internal/auth/w.go", "package auth\n", "feat(auth): add w"+authRisk)
				gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "merge v1", v1)
			}
			commitFile(t, repo, "internal/auth/d.go", "package auth\n", "feat(auth): add d"+authRisk)
			b := noteBaseline(t, repo)
			t.Logf("baseline %s v1 %s u %s", b, v1[:7], u)
			if isAncestor(repo, u, b) {
				t.Errorf("baseline %s at or above uncovered %s", b, u)
			}
			if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, u) {
				t.Errorf("guard does not list u: %q", got)
			}
			passClears(t, repo, b)
		})
	}
}

// Literal v1 then v2 both in ref via ff (pass head v2 in ref): boundary is v2, plain passing head.
// Then literal v1 only, nothing uncovered below: boundary v1.
func TestLiteralCleanBelow(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	fbase := fullRef(t, repo, "HEAD")
	v1, _ := other(t, repo, fbase, shortHead(t, repo))
	gitIn(t, repo, "merge", "-q", "--ff-only", v1)
	commitFile(t, repo, "internal/auth/d.go", "package auth\n", "feat(auth): add d"+authRisk)
	if b := noteBaseline(t, repo); !strings.HasPrefix(v1, b) {
		t.Errorf("baseline %s, want v1 %s", b, v1)
	}
	if got := unverifiedProblem(repo, "HEAD"); strings.Contains(got, "add v1") {
		t.Errorf("v1 counted: %q", got)
	}
}
