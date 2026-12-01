package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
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

func TestSessionStartWarnsAboutEvidenceSizeWeekly(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	root := filepath.Join(repo, ".git", "bushi", "evidence")
	folder := func(name string) string {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	big := filepath.Join(folder("feat-x"), "shot.png")
	grow := func(size int64) {
		f, err := os.OpenFile(big, os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			err = f.Truncate(size)
			f.Close()
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	grow(100 << 20)
	for i := 0; i < 50; i++ {
		folder(fmt.Sprintf("gone-%d", i))
	}
	startup := map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"}
	if got := sessionStartOutput(t, startup); got.SystemMessage != "" || offersPrune(got) {
		t.Errorf("100 MB and 50 branchless folders warned: %+v", got)
	}

	folder("gone-50")
	for _, source := range []string{"resume", "compact", "clear"} {
		if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": source, "session_id": "s1"}); got.SystemMessage != "" || offersPrune(got) {
			t.Errorf("%s warned: %+v", source, got)
		}
	}
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1", "agent_type": "bushi-writer"}); offersPrune(got) {
		t.Errorf("a subagent's startup offered pruning: %+v", got)
	}
	got := sessionStartOutput(t, startup)
	want := `Bushi: 100 MB of check evidence in this repository; 51 of 52 branch folders have no local branch. Run "bushi evidence prune" to list what can go; it deletes nothing without --yes.`
	if got.SystemMessage != want || !offersPrune(got) || !strings.Contains(got.HookSpecificOutput.AdditionalContext, want) {
		t.Errorf("51 branchless folders: %+v, want %q and the offer", got, want)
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

	if err := os.Remove(filepath.Join(root, "gone-50")); err != nil {
		t.Fatal(err)
	}
	grow(100<<20 + 1)
	week := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(repo, ".git", "bushi", "evidence-warned"), week, week); err != nil {
		t.Fatal(err)
	}
	want = `Bushi: 101 MB of check evidence in this repository; 50 of 51 branch folders have no local branch. Run "bushi evidence prune" to list what can go; it deletes nothing without --yes.`
	if got := sessionStartOutput(t, startup); got.SystemMessage != want || !offersPrune(got) {
		t.Errorf("over 100 MB a week later: %+v, want %q and the offer", got, want)
	}
	for _, name := range []string{"feat-x", "gone-0"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("the hook removed %s: %v", name, err)
		}
	}
}

func TestSessionStartEvidenceWarningIsWeeklyAndReadOnly(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	root := filepath.Join(repo, ".git", "bushi", "evidence")
	for i := 0; i <= 50; i++ {
		p := filepath.Join(root, fmt.Sprintf("gone-%d", i), "abc1234", "evidence.md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(fmt.Sprintf("# evidence %d\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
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
