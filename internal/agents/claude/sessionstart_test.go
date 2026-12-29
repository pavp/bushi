package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// templateRepo is a repository on main with one empty commit, built once and copied by repoOnBranch: git init
// and commit are the costliest fixture steps, and hundreds of tests repeat them. The processes of one
// scripts/test.sh run share it in BUSHI_TEST_SHARED; without that, each process builds its own.
var templateRepo struct {
	once sync.Once
	dir  string
	err  error
}

func repoOnBranch(t *testing.T, branch string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	templateRepo.once.Do(func() {
		shared := ""
		if root := os.Getenv("BUSHI_TEST_SHARED"); root != "" {
			shared = filepath.Join(root, "template-repo")
			if _, err := os.Stat(shared); err == nil {
				templateRepo.dir = shared
				return
			}
		}
		templateRepo.dir, templateRepo.err = os.MkdirTemp("", "bushi-template-repo-")
		if templateRepo.err != nil {
			return
		}
		for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "a"}} {
			if out, err := exec.Command("git", append([]string{"-C", templateRepo.dir}, args...)...).CombinedOutput(); err != nil {
				templateRepo.err = fmt.Errorf("git %v: %v %s", args, err, out)
				return
			}
		}
		// The first process to finish wins; another keeps its own.
		if shared != "" && os.Rename(templateRepo.dir, shared) == nil {
			templateRepo.dir = shared
		}
	})
	if templateRepo.err != nil {
		t.Fatal(templateRepo.err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(templateRepo.dir)); err != nil {
		t.Fatal(err)
	}
	// The branch is created for real in each copy, so its reflog and HEAD belong to this test.
	if out, err := exec.Command("git", "-C", dir, "switch", "-q", "-c", branch).CombinedOutput(); err != nil {
		t.Fatalf("git switch -c %s: %v %s", branch, err, out)
	}
	return dir
}

// withBushiConfig isolates the config directory with Bushi's output style, so SessionStart's user
// warnings stay out of tests about the announcement.
func withBushiConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"outputStyle":"`+styleName+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runSessionStart(t *testing.T, input map[string]any) string {
	t.Helper()
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	if err := SessionStart(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return ""
	}
	var got struct {
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	dec := json.NewDecoder(&out)
	if err := dec.Decode(&got); err != nil || dec.More() {
		t.Fatalf("output is not one JSON object: %v", err)
	}
	if got.HookSpecificOutput.HookEventName != "SessionStart" {
		t.Fatalf("hookEventName = %q", got.HookSpecificOutput.HookEventName)
	}
	return got.HookSpecificOutput.AdditionalContext
}

func putDoc(t *testing.T, repo, name, content string) string {
	t.Helper()
	path := filepath.Join(repo, ".bushi", "tasks", name+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSessionStartAnnouncesTheBranchDocument(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	path := putDoc(t, repo, "demo", hookDoc)
	putDoc(t, repo, "other", strings.NewReplacer("task: demo", "task: other", "branch: feat/demo", "branch: feat/other").Replace(hookDoc))
	got := runSessionStart(t, map[string]any{"cwd": repo, "source": "compact"})
	if !strings.Contains(got, path) || !strings.Contains(got, "reconcile") || strings.Contains(got, "other.md") {
		t.Errorf("context = %q", got)
	}
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir == "" || !strings.Contains(got, "config directory is ") || !strings.Contains(got, filepath.Base(dir)+"; recent prompts that memory tools show may belong to another instance") {
		t.Errorf("context does not name the instance %q: %q", dir, got)
	}
	if exclude, _ := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude")); !strings.Contains(string(exclude), ".bushi/") {
		t.Error("the announcer did not exclude .bushi/")
	}
}

func TestSessionStartAnnouncesAnOpenCheckpointOnEverySource(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", strings.TrimRight(hookDoc, "\n")+"\n- L2 2026-11-29 checkpoint: stop after T1 so I can review\n")
	for _, source := range []string{"startup", "resume", "compact", "clear"} {
		got := runSessionStart(t, map[string]any{"cwd": repo, "source": source})
		if !strings.Contains(got, "Open checkpoint L2: stop after T1 so I can review") || !strings.Contains(got, "wait for the user's next message") || !strings.Contains(got, `saying "closes L2"`) {
			t.Errorf("%s: context = %q", source, got)
		}
	}
}

func TestSessionStartAnnouncesOnASliceBranch(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo-2-rules")
	path := putDoc(t, repo, "demo", hookDoc)
	if got := runSessionStart(t, map[string]any{"cwd": repo, "source": "startup"}); !strings.Contains(got, path) {
		t.Errorf("context = %q", got)
	}
}

func TestSessionStartReportsValidationErrors(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", strings.Replace(hookDoc, " Route: inline.", "", 1))
	if got := runSessionStart(t, map[string]any{"cwd": repo, "source": "startup"}); !strings.Contains(got, "Route: <inline|delegated>.") {
		t.Errorf("context lacks the validation error: %q", got)
	}
}

func TestSessionStartIsSilent(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/none")
	putDoc(t, repo, "demo", hookDoc)
	tests := []struct {
		name  string
		input map[string]any
	}{
		{"no document for the branch", map[string]any{"cwd": repo, "source": "startup"}},
		{"a branch that only shares a prefix", map[string]any{"cwd": repoOnBranch(t, "feat/demo-extra"), "source": "startup"}},
		{"started as an agent", map[string]any{"cwd": repo, "source": "startup", "agent_type": "bushi-writer"}},
		{"not a repository", map[string]any{"cwd": t.TempDir(), "source": "startup"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runSessionStart(t, tt.input); got != "" {
				t.Errorf("context = %q, want none", got)
			}
		})
	}
}
