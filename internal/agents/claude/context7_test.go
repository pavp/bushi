package claude

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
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
			f.write(t, filepath.Join(f.config, ".claude.json"), `{"projects": {"`+f.project+`": {"mcpServers": {"context7": {"type": "stdio", "command": "npx"}}}}}`)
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
