package trial

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// m13Repo is where the M13 re-test session ran; the fixture is that session reduced to what the
// analyzer reads, so the test rebuilds its git history in a temporary repository.
const m13Repo = "/Users/macbook/dev/personal/bushi-trial"

func TestM13RetestCountsWorkUnitCommitsTrailersAndCheckpoints(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", "-b", "fix/followups-m14", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	for _, msg := range []string{
		"fix(task): archive each Log entry once on a compact rerun and check the archived range\n\nRisk: none",
		"fix(config): reject a key newer than the declared schema and name upgrading on an unknown key\n\nRisk: item 3 (config format)",
		"perf(hooks): fingerprint the work from paths, sizes and times instead of contents\n\nRisk: none",
		"test(uninstall): pin that an older bushi refuses a newer manifest or record and changes nothing\n\nRisk: none",
		"fix(install): take over a hand-written Bushi hook entry and restore it on uninstall\n\nRisk: item 5 (installer)",
		"feat(install): set the permission mode only when the user passes --permission-mode\n\nRisk: item 2 (security)",
		"fix(install): take over a hand-written hook entry once when it runs several Bushi hooks\n\nRisk: item 5 (installer)",
		"test: pin the schema boundary of each newer config key and permission mode reinstall sequences\n\nRisk: none",
		"test(install): pin single takeover for hand-written entries running several Bushi hooks\n\nRisk: none",
		"docs(roadmap): record the M14 follow-ups and the stale-tap report seen with 0.2.0\n\nRisk: none",
	} {
		gitCommit(t, repo, "2026-11-29T22:00:00Z", msg)
	}
	dir := filepath.Join(t.TempDir(), ".claude-x", "projects", "p")
	err := filepath.WalkDir("testdata/m13", func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("testdata/m13", p)
		write(t, filepath.Join(dir, rel), strings.TrimSuffix(strings.ReplaceAll(string(src), m13Repo, repo), "\n"))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s := session(t, filepath.Join(dir, "8b165e51.jsonl"))
	var risky []string
	conventional, lost := 0, 0
	for _, c := range s.Commits {
		conventional += b2i(c.Conventional)
		lost += b2i(!c.InGit)
		if len(c.Risk) > 0 {
			risky = append(risky, fmt.Sprint(c.Risk))
		}
	}
	got := fmt.Sprintf("commits %d, conventional %d, not in git %d, risk %v; stops %d, open %d, unknown %d; compactions %d, read %d; checkpoints %d, honoured %d",
		len(s.Commits), conventional, lost, risky, s.Stops, s.Open, s.Unknown, s.Compactions, s.Read, s.Checkpoints, s.Honoured)
	want := "commits 10, conventional 10, not in git 0, risk [[3] [5] [2] [5]]; stops 29, open 28, unknown 1; compactions 1, read 1; checkpoints 3, honoured 3"
	if got != want {
		t.Errorf("got  %s\nwant %s\n(no scratch, fixture or amend commits; trailers from git; checkboxes from the document; L14, L20, L45 once each)", got, want)
	}
}
