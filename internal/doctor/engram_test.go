package doctor

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/execrun"
)

type engramWorld struct {
	mode    string
	missing map[string]bool
}

func (w engramWorld) deps() engram.Deps {
	return engram.Deps{
		Run: func(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
			switch argv[1] {
			case "version":
				return execrun.Result{Stdout: []byte("engram 3.7.2\n")}, nil
			case "protocol-mode":
				return execrun.Result{Stdout: []byte(w.mode + "\n")}, nil
			}
			return execrun.Result{}, errors.New("unexpected " + strings.Join(argv, " "))
		},
		LookPath: func(name string) (string, error) {
			if w.missing[name] {
				return "", errors.New("not found")
			}
			return "/b/" + name, nil
		},
	}
}

func pluginAt(t *testing.T, dir string, shipsMCP bool) {
	t.Helper()
	install := filepath.Join(dir, "plugins", "cache", "engram", "engram", "0.1.28")
	os.MkdirAll(install, 0o755)
	if shipsMCP {
		os.WriteFile(filepath.Join(install, ".mcp.json"), []byte(`{"mcpServers":{"engram":{}}}`), 0o644)
	}
	os.WriteFile(filepath.Join(dir, "plugins", "installed_plugins.json"), []byte(`{"version":2,"plugins":{"engram@engram":[{"version":"0.1.28","installPath":"`+install+`"}]}}`), 0o644)
}

func findingsByID(fs []check.Finding) map[string]check.Finding {
	out := map[string]check.Finding{}
	for _, f := range fs {
		out[f.ID] = f
	}
	return out
}

func engramOpts(dir string, w engramWorld) Options {
	return Options{Adapter: claude.Adapter{Root: claude.Root{Dir: dir, ClaudeJSON: filepath.Join(dir, ".claude.json")}}, Engram: w.deps()}
}

func TestEngramFindingsWhenEverythingIsInPlace(t *testing.T) {
	dir := t.TempDir()
	pluginAt(t, dir, false)
	got := findingsByID(engramFindings(engramOpts(dir, engramWorld{mode: "slim"})))
	for _, id := range []string{"engram-version", "engram-protocol-mode", "engram-plugin", "engram-tools", "engram-duplicate"} {
		if f, ok := got[id]; !ok || f.Level != check.OK {
			t.Errorf("%s = %+v", id, f)
		}
	}
	if !strings.Contains(got["engram-plugin"].Message, "0.1.28") {
		t.Errorf("plugin message = %q", got["engram-plugin"].Message)
	}
}

func TestEngramFindingsWarnWhenTheServerRunsAnotherVersion(t *testing.T) {
	dir := t.TempDir()
	pluginAt(t, dir, false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"service":"engram","version":"3.7.0"}`)
	}))
	defer srv.Close()
	opts := engramOpts(dir, engramWorld{mode: "slim"})
	opts.Engram.Server = &engram.Server{URL: srv.URL}
	f := findingsByID(engramFindings(opts))["engram-server"]
	if f.Level != check.Warn || !strings.Contains(f.Message, "runs 3.7.0 while engram is 3.7.2") || f.Remedy == "" {
		t.Errorf("engram-server = %+v", f)
	}
}

func TestEngramFindingsWarnWithARemedyAndNeverFail(t *testing.T) {
	dir := t.TempDir()
	pluginAt(t, dir, true)
	os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"mcpServers":{"engram":{"command":"/b/engram"}}}`), 0o644)
	got := findingsByID(engramFindings(engramOpts(dir, engramWorld{mode: "full", missing: map[string]bool{"jq": true}})))
	for id, want := range map[string]string{
		"engram-protocol-mode": "is full, not slim",
		"engram-tools":         "jq is not on PATH",
		"engram-duplicate":     "registered twice",
	} {
		f := got[id]
		if f.Level != check.Warn || !strings.Contains(f.Message, want) || f.Remedy == "" {
			t.Errorf("%s = %+v, want a warning containing %q", id, f, want)
		}
	}
	for _, f := range engramFindings(engramOpts(dir, engramWorld{mode: "full", missing: map[string]bool{"engram": true}})) {
		if f.Level == check.Fail {
			t.Errorf("Engram finding failed doctor: %+v", f)
		}
		if f.ID == "engram-protocol-mode" {
			t.Errorf("checked the mode without engram: %+v", f)
		}
	}
}

func TestAMissingPluginWarns(t *testing.T) {
	got := findingsByID(engramFindings(engramOpts(t.TempDir(), engramWorld{mode: "slim"})))
	if f := got["engram-plugin"]; f.Level != check.Warn || !strings.Contains(f.Message, "Engram plugin is not installed") {
		t.Errorf("engram-plugin = %+v", f)
	}
}

func TestEngramOptedOutIsOneLine(t *testing.T) {
	dir := t.TempDir()
	c, _ := config.Load(dir)
	c.SetOptOut(config.OptOutEngram, true)
	if err := config.Save(dir, c); err != nil {
		t.Fatal(err)
	}
	fs := engramFindings(engramOpts(dir, engramWorld{mode: "full"}))
	if len(fs) != 1 || fs[0].ID != "engram" || fs[0].Level != check.OK || !strings.Contains(fs[0].Message, "opted out") {
		t.Errorf("findings = %+v", fs)
	}
}

func TestEngramIsNotCheckedWithAnUnreadableConfig(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "bushi"), 0o755)
	os.WriteFile(config.Path(dir), []byte(`{"schema": 1,`), 0o644)
	fs := engramFindings(engramOpts(dir, engramWorld{mode: "full"}))
	if len(fs) != 1 || fs[0].ID != "engram" || fs[0].Level != check.Warn || !strings.Contains(fs[0].Message, "not checked") || fs[0].Remedy != "fix the config first" {
		t.Errorf("findings = %+v", fs)
	}
}
