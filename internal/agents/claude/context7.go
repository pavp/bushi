package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
)

const probeTimeout = 3 * time.Second

// HTTPProbe counts any HTTP response as reachable: the endpoint speaks MCP, not plain GET.
func HTTPProbe(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// context7Findings reports what changes Bushi's Context7 entry in practice; ownership itself is the artifact check.
func (a Adapter) context7Findings(layers []settingsFile) []check.Finding {
	docs := content.DocsServer()
	consumers := []check.Consumer{check.Doctor}
	finding := func(level check.Level, message, remedy string) check.Finding {
		return check.Finding{ID: "context7", Level: level, Consumers: consumers, Message: message, Remedy: remedy}
	}
	cfg, err := config.Load(a.Root.Dir)
	if err != nil {
		return []check.Finding{finding(check.Warn, "not checked: the opt-outs in the Bushi config are unknown", "fix the config first")}
	}
	if cfg.OptedOut(config.OptOutContext7) {
		return []check.Finding{finding(check.OK, "opted out: Bushi installs no Context7 server", "")}
	}
	var out []check.Finding
	if a.Cwd != "" {
		if key := claudeProjectKey(a.Cwd); hasServer(readJSON(a.Root.ClaudeJSON), docs.Name, "projects", key, "mcpServers") {
			out = append(out, finding(check.Warn, fmt.Sprintf("a local scope %s entry for %s in %s takes precedence over Bushi's", docs.Name, key, a.Root.ClaudeJSON),
				"remove it with claude mcp remove --scope local "+docs.Name+" to use Bushi's"))
		}
		if mcp := filepath.Join(a.Cwd, ".mcp.json"); hasServer(readJSON(mcp), docs.Name, "mcpServers") {
			out = append(out, finding(check.Warn, fmt.Sprintf("the project scope %s entry in %s takes precedence over Bushi's", docs.Name, mcp), "leave it if the project wants it; otherwise remove it from "+mcp))
		}
	}
	for _, l := range layers {
		plugins, _ := l.doc["enabledPlugins"].(map[string]any)
		for name, on := range plugins {
			if on == true && strings.HasPrefix(name, docs.Name+"@") {
				out = append(out, finding(check.Warn, fmt.Sprintf("plugin %s, enabled in %s, also provides %s, so its tools load twice", name, l.path, docs.Name),
					"disable the plugin or opt out of Bushi's server with bushi install --no-context7"))
			}
		}
	}
	switch {
	case a.Probe == nil:
		out = append(out, finding(check.OK, docs.URL+" not checked (--offline)", ""))
	default:
		if err := a.Probe(context.Background(), docs.URL); err != nil {
			out = append(out, finding(check.Warn, fmt.Sprintf("%s is not reachable (%v)", docs.URL, err), "check the network or proxy; library lookups fail until it answers"))
		} else if len(out) == 0 {
			out = append(out, finding(check.OK, docs.URL+" is reachable", ""))
		}
	}
	return out
}

// claudeProjectKey is the .claude.json projects key Claude Code 2.1.332 uses for dir (observed, not
// documented): the main repository root with symlinks resolved, also from a subdirectory or a worktree,
// and dir itself outside git.
func claudeProjectKey(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	common, err := gitOutput(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return dir
	}
	root := filepath.Dir(common)
	if filepath.Base(common) != ".git" {
		// A submodule's common directory sits inside the superproject's .git/modules.
		if root, err = gitOutput(dir, "rev-parse", "--show-toplevel"); err != nil {
			return dir
		}
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	return root
}

func readJSON(path string) map[string]any {
	var doc map[string]any
	if data, err := os.ReadFile(path); err == nil {
		json.Unmarshal(data, &doc)
	}
	return doc
}

func hasServer(doc map[string]any, name string, path ...string) bool {
	var v any = doc
	for _, k := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return false
		}
		v = m[k]
	}
	servers, _ := v.(map[string]any)
	_, ok := servers[name]
	return ok
}
