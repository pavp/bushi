package claude

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

func TestContext7Findings(t *testing.T) {
	unreachable := func(context.Context, string) error { return errors.New("dial tcp: no route to host") }
	reachable := func(context.Context, string) error { return nil }
	tests := []struct {
		name    string
		setup   func(f settingsFixture)
		probe   func(context.Context, string) error
		level   check.Level
		mention string
	}{
		{"reachable", nil, reachable, check.OK, "reachable"},
		{"unreachable is a warning", nil, unreachable, check.Warn, "no route to host"},
		{"offline skips the probe", nil, nil, check.OK, "--offline"},
		{"opted out", func(f settingsFixture) {
			f.write(t, filepath.Join(f.config, "bushi", "config.json"), `{"schema": 1, "optOuts": ["context7"]}`)
		}, unreachable, check.OK, "opted out"},
		{"local scope entry shadows Bushi's", func(f settingsFixture) {
			key, _ := filepath.EvalSymlinks(f.project)
			f.write(t, filepath.Join(f.config, ".claude.json"), `{"projects": {"`+key+`": {"mcpServers": {"context7": {"type": "stdio", "command": "npx"}}}}}`)
		}, reachable, check.Warn, "local scope"},
		{"project .mcp.json shadows Bushi's", func(f settingsFixture) {
			f.write(t, filepath.Join(f.project, ".mcp.json"), `{"mcpServers": {"context7": {"type": "http", "url": "https://mcp.context7.com/mcp"}}}`)
		}, reachable, check.Warn, ".mcp.json"},
		{"plugin duplicates Bushi's", func(f settingsFixture) {
			f.write(t, filepath.Join(f.config, "settings.json"), `{"enabledPlugins": {"context7@claude-plugins-official": true}}`)
		}, reachable, check.Warn, "context7@claude-plugins-official"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newSettingsFixture(t)
			if tt.setup != nil {
				tt.setup(f)
			}
			a := f.adapter(f.project)
			a.Root.ClaudeJSON = filepath.Join(f.config, ".claude.json")
			a.Probe = tt.probe
			got := only(a.RuntimeChecks("/opt/bin/bushi"), "context7")
			for _, g := range got {
				if g.Level == tt.level && strings.Contains(g.Text(), tt.mention) {
					return
				}
			}
			t.Errorf("context7 = %+v, want a %s mentioning %q", got, tt.level, tt.mention)
		})
	}
}

func TestHTTPProbeTreatsAnyResponseAsReachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusMethodNotAllowed) }))
	defer srv.Close()
	if err := HTTPProbe(context.Background(), srv.URL); err != nil {
		t.Errorf("a 405 response counted as unreachable: %v", err)
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	if err := HTTPProbe(context.Background(), "http://"+addr); err == nil {
		t.Error("a closed port counted as reachable")
	}
}

// Claude Code keys a local scope server by the main repository root with symlinks resolved, from a
// subdirectory, a symlinked path or a worktree alike, and by the working directory outside git.
func TestContext7FindsTheLocalScopeEntryUnderClaudeCodesProjectKey(t *testing.T) {
	git := func(t *testing.T, dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t", "-c", "user.name=t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	tests := []struct {
		name string
		// layout builds the tree under base and returns doctor's working directory and the key Claude Code writes.
		layout func(t *testing.T, base string) (cwd, key string)
	}{
		{"subdirectory of a repository", func(t *testing.T, base string) (string, string) {
			repo := filepath.Join(base, "repo")
			os.MkdirAll(filepath.Join(repo, "sub"), 0o755)
			git(t, repo, "init", "-q")
			return filepath.Join(repo, "sub"), repo
		}},
		{"symlinked path to a repository", func(t *testing.T, base string) (string, string) {
			repo := filepath.Join(base, "repo")
			os.MkdirAll(repo, 0o755)
			git(t, repo, "init", "-q")
			link := filepath.Join(base, "link")
			os.Symlink(repo, link)
			return link, repo
		}},
		{"worktree of a repository", func(t *testing.T, base string) (string, string) {
			repo := filepath.Join(base, "repo")
			os.MkdirAll(repo, 0o755)
			git(t, repo, "init", "-q")
			git(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
			git(t, repo, "worktree", "add", "-q", filepath.Join(base, "wt"))
			return filepath.Join(base, "wt"), repo
		}},
		{"directory outside git", func(t *testing.T, base string) (string, string) {
			dir := filepath.Join(base, "plain")
			os.MkdirAll(dir, 0o755)
			return dir, dir
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_CEILING_DIRECTORIES", base)
			cwd, key := tt.layout(t, base)
			f := newSettingsFixture(t)
			claudeJSON := filepath.Join(f.config, ".claude.json")
			f.write(t, claudeJSON, `{"projects": {"`+key+`": {"mcpServers": {"context7": {"type": "stdio", "command": "npx"}}}}}`)
			a := f.adapter(cwd)
			a.Root.ClaudeJSON = claudeJSON
			a.Probe = func(context.Context, string) error { return nil }
			for _, g := range only(a.RuntimeChecks("/opt/bin/bushi"), "context7") {
				if g.Level == check.Warn && strings.Contains(g.Text(), "local scope") && strings.Contains(g.Text(), key) {
					return
				}
			}
			t.Errorf("no local scope warning naming %s for cwd %s", key, cwd)
		})
	}
}
