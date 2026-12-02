package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sessionStartOutput(t *testing.T, input map[string]any) hookOutput {
	t.Helper()
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	if err := SessionStart(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var got hookOutput
	if out.Len() > 0 {
		if err := json.NewDecoder(&out).Decode(&got); err != nil {
			t.Fatal(err)
		}
	}
	return got
}

// offersPrune reports whether the hook told the model to offer pruning the evidence.
func offersPrune(o hookOutput) bool {
	return o.HookSpecificOutput != nil && strings.Contains(o.HookSpecificOutput.AdditionalContext, "bushi evidence prune")
}

func TestSessionStartWarnsTheUser(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	repo := repoOnBranch(t, "feat/x")
	got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	if !strings.Contains(got.SystemMessage, "outputStyle is not set") || got.HookSpecificOutput != nil {
		t.Errorf("no output style: %+v", got)
	}

	if err := os.WriteFile(filepath.Join(config, "settings.json"), []byte(`{"outputStyle":"`+styleName+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "resume", "session_id": "s1"}); got.SystemMessage != "" {
		t.Errorf("Bushi's style and no shadowing warned: %q", got.SystemMessage)
	}

	agents := filepath.Join(repo, ".claude", "agents")
	if err := os.MkdirAll(agents, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agents, "bushi-writer.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got = sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	if !strings.Contains(got.SystemMessage, "bushi-writer") || strings.Contains(got.SystemMessage, "outputStyle") {
		t.Errorf("shadowed agent: %q", got.SystemMessage)
	}
	for _, in := range []map[string]any{
		{"cwd": repo, "source": "compact", "session_id": "s1"},
		{"cwd": repo, "source": "startup", "session_id": "s1", "agent_type": "bushi-writer"},
	} {
		if got := sessionStartOutput(t, in); got.SystemMessage != "" {
			t.Errorf("%v warned: %q", in, got.SystemMessage)
		}
	}
}

// evidenceFolder writes a branch folder of the evidence store with evidence.md and, unless media is
// negative, a shot.png of media bytes, everything last modified days ago.
func evidenceFolder(t *testing.T, repo, name string, media int64, days int) string {
	t.Helper()
	dir := filepath.Join(repo, ".git", "bushi", "evidence", name)
	if err := os.MkdirAll(filepath.Join(dir, "abc1234"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "abc1234", "evidence.md"), []byte("# evidence "+name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if media >= 0 {
		f, err := os.OpenFile(filepath.Join(dir, "abc1234", "shot.png"), os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			err = f.Truncate(media)
			f.Close()
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	when := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	err := filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, when, when)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSessionStartWarnsAboutEvidenceSizeWeekly(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	root := filepath.Join(repo, ".git", "bushi", "evidence")
	// Prune keeps the current branch's folder and folders of gone branches younger than 30 days.
	evidenceFolder(t, repo, "feat-x", 200<<20, 40)
	for i := 0; i < 51; i++ {
		evidenceFolder(t, repo, fmt.Sprintf("young-%d", i), 1024, 5)
	}
	for i := 0; i < 50; i++ {
		evidenceFolder(t, repo, fmt.Sprintf("gone-%d", i), 1024, 40)
	}
	startup := map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"}
	if got := sessionStartOutput(t, startup); got.SystemMessage != "" || offersPrune(got) {
		t.Errorf("200 MB prune keeps and 50 folders it prunes warned: %+v", got)
	}

	evidenceFolder(t, repo, "gone-50", 1024, 40)
	for _, source := range []string{"resume", "compact", "clear"} {
		if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": source, "session_id": "s1"}); got.SystemMessage != "" || offersPrune(got) {
			t.Errorf("%s warned: %+v", source, got)
		}
	}
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1", "agent_type": "bushi-writer"}); offersPrune(got) {
		t.Errorf("a subagent's startup offered pruning: %+v", got)
	}
	got := sessionStartOutput(t, startup)
	want := `Bushi: "bushi evidence prune" can free 51 KB of check evidence in this repository, from 51 of 103 branch folders. Run it to list what can go; it deletes nothing without --yes.`
	if got.SystemMessage != want || !offersPrune(got) || !strings.Contains(got.HookSpecificOutput.AdditionalContext, want) {
		t.Fatalf("51 prunable folders: %+v, want %q and the offer", got, want)
	}
	for _, rule := range []string{"first request", "offer once", "bushi evidence prune --yes", "only when the user answers yes to that list", "never --all", "do not offer again", "non-interactive"} {
		if !strings.Contains(got.HookSpecificOutput.AdditionalContext, rule) {
			t.Errorf("the offer lacks %q: %q", rule, got.HookSpecificOutput.AdditionalContext)
		}
	}
	if strings.Contains(got.SystemMessage, "gone-") || strings.Contains(got.SystemMessage, "feat-x") {
		t.Errorf("the message lists folders: %q", got.SystemMessage)
	}
	if got := sessionStartOutput(t, startup); got.SystemMessage != "" || offersPrune(got) {
		t.Errorf("warned twice within a week: %+v", got)
	}

	if err := os.RemoveAll(filepath.Join(root, "gone-50")); err != nil {
		t.Fatal(err)
	}
	week := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(repo, ".git", "bushi", "evidence-warned"), week, week); err != nil {
		t.Fatal(err)
	}
	evidenceFolder(t, repo, "gone-0", 100<<20-49*1024, 40)
	if got := sessionStartOutput(t, startup); got.SystemMessage != "" || offersPrune(got) {
		t.Errorf("exactly 100 MB to free warned: %+v", got)
	}
	evidenceFolder(t, repo, "gone-0", 100<<20-49*1024+1, 40)
	want = `Bushi: "bushi evidence prune" can free 101 MB of check evidence in this repository, from 50 of 102 branch folders. Run it to list what can go; it deletes nothing without --yes.`
	if got := sessionStartOutput(t, startup); got.SystemMessage != want || !offersPrune(got) {
		t.Errorf("over 100 MB a week later: %+v, want %q and the offer", got, want)
	}
	for _, name := range []string{"feat-x", "gone-0", "young-0"} {
		if _, err := os.Stat(filepath.Join(root, name, "abc1234", "shot.png")); err != nil {
			t.Errorf("the hook removed %s: %v", name, err)
		}
	}
}

func TestSessionStartEvidenceWarningIsWeeklyAndReadOnly(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	root := filepath.Join(repo, ".git", "bushi", "evidence")
	for i := 0; i <= 50; i++ {
		evidenceFolder(t, repo, fmt.Sprintf("gone-%d", i), 10, 40)
	}
	// Prune keeps text, so folders without media or scratch free nothing.
	for i := 0; i < 60; i++ {
		evidenceFolder(t, repo, fmt.Sprintf("text-%d", i), -1, 40)
	}
	snapshot := func() map[string]string {
		files := map[string]string{}
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				var body []byte
				body, err = os.ReadFile(p)
				files[p] = string(body)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	before := snapshot()
	startup, _ := json.Marshal(map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	var out bytes.Buffer
	if err := SessionStart(bytes.NewReader(startup), &out); err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(out.Bytes(), &keys); err != nil {
		t.Fatal(err)
	}
	if _, ok := keys["systemMessage"]; !ok || len(keys) != 2 || !strings.Contains(string(keys["hookSpecificOutput"]), "bushi evidence prune --yes") {
		t.Errorf("output %s, want the systemMessage and the offer to the model", out.String())
	}
	if !strings.Contains(string(keys["systemMessage"]), "can free 510 B of check evidence in this repository, from 51 of 111 branch folders") {
		t.Errorf("systemMessage %s, want 510 B from 51 of 111 folders", keys["systemMessage"])
	}

	days6 := time.Now().Add(-6 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(repo, ".git", "bushi", "evidence-warned"), days6, days6); err != nil {
		t.Fatal(err)
	}
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"}); got.SystemMessage != "" {
		t.Errorf("warned again 6 days later: %q", got.SystemMessage)
	}
	after := snapshot()
	if len(after) != len(before) {
		t.Errorf("%d evidence files before, %d after", len(before), len(after))
	}
	for p, body := range before {
		if after[p] != body {
			t.Errorf("%s changed: %q, was %q", p, after[p], body)
		}
	}
}

func TestEvidenceWarningCountsOnlyRealBranchFolders(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	root := filepath.Join(repo, ".git", "bushi", "evidence")
	for i := 0; i <= 50; i++ {
		evidenceFolder(t, repo, fmt.Sprintf("gone-%d", i), 10, 40)
	}
	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "gone-link")); err != nil {
		t.Fatal(err)
	}
	got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	if !strings.Contains(got.SystemMessage, "from 51 of 51 branch folders") {
		t.Errorf("systemMessage %q, want 51 of 51 branch folders", got.SystemMessage)
	}
}

func TestEvidenceWarningIgnoresWhatPruneKeeps(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, args := range [][]string{
		{"switch", "-q", "-c", "feat/unmerged", "main"}, {"commit", "-q", "--allow-empty", "-m", "unmerged"}, {"switch", "-q", "feat/x"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	for i := 0; i < 60; i++ {
		evidenceFolder(t, repo, fmt.Sprintf("text-%d", i), -1, 40)
	}
	evidenceFolder(t, repo, "feat-unmerged", 200<<20, 40)
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"}); got.SystemMessage != "" || offersPrune(got) {
		t.Errorf("60 text-only folders and 200 MB on an unmerged branch warned: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(repo, ".git", "bushi", "evidence-warned")); err == nil {
		t.Error("a silent start-up wrote evidence-warned")
	}
}

func TestEvidenceWarningNeverAsksTheForge(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	if out, err := exec.Command("git", "-C", repo, "remote", "add", "origin", "https://example.invalid/r.git").CombinedOutput(); err != nil {
		t.Fatalf("git remote add: %v %s", err, out)
	}
	for i := 0; i <= 50; i++ {
		evidenceFolder(t, repo, fmt.Sprintf("gone-%d", i), 10, 40)
	}
	// A fake gh on PATH that leaves a mark when called, so the test never reaches a forge.
	bin, called := t.TempDir(), filepath.Join(t.TempDir(), "gh-called")
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\ntouch '"+called+"'\necho '[]'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	if !strings.Contains(got.SystemMessage, "can free 510 B") {
		t.Errorf("systemMessage %q, want can free 510 B", got.SystemMessage)
	}
	if _, err := os.Stat(called); err == nil {
		t.Error("the start-up notice asked the forge")
	}
}
