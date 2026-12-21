package pi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

func TestWebSettingsPathFollowsPiWebAccess(t *testing.T) {
	home, xdg := t.TempDir(), t.TempDir()
	agent := filepath.Join(home, ".pi", "agent")
	legacy := filepath.Join(home, ".pi", "web-search.json")
	inXDG := filepath.Join(xdg, "pi", "web-search.json")
	custom := map[string]string{"PI_CODING_AGENT_DIR": "/custom", "XDG_CONFIG_HOME": xdg}
	for _, tc := range []struct {
		name, dir string
		env       map[string]string
		existing  []string
		want      string
	}{
		{"the agent directory", agent, nil, nil, filepath.Join(agent, "web-search.json")},
		{"the variable wins", "/custom", custom, []string{legacy, inXDG}, "/custom/web-search.json"},
		{"XDG", agent, map[string]string{"XDG_CONFIG_HOME": xdg}, nil, inXDG},
		{"XDG before legacy", agent, map[string]string{"XDG_CONFIG_HOME": xdg}, []string{legacy, inXDG}, inXDG},
		{"legacy before a new XDG file", agent, map[string]string{"XDG_CONFIG_HOME": xdg}, []string{legacy}, legacy},
		{"legacy before a new agent file", agent, nil, []string{legacy}, legacy},
		{"the agent file before legacy", agent, nil, []string{legacy, filepath.Join(agent, "web-search.json")}, filepath.Join(agent, "web-search.json")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, f := range tc.existing {
				put(t, f, "{}")
				defer os.Remove(f)
			}
			if got := WebSettingsPath(func(k string) string { return tc.env[k] }, home, tc.dir); got != tc.want {
				t.Errorf("path = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestDoctorNamesTheWebLimitsThatNoLongerHold(t *testing.T) {
	const locked = `"searchRouting":{"providers":["exa","parallel-mcp"],"fallbackOn":["transient","quota","network","invalid-response"]},"openaiSearchProviders":[],"workflow":"none"`
	for _, tc := range []struct {
		name, settings string
		gaps           []string
	}{
		{"as Bushi wrote it, with the user's additions", `{` + locked + `,"retrievalOnly":true,"webSearch":{"allowedProviders":["exa","parallel-mcp"],"enabled":true},"exaApiKey":"k"}`, nil},
		{"other providers and models", `{` + locked + `,"retrievalOnly":false,"webSearch":{"allowedProviders":["exa","openai"]}}`, []string{"retrievalOnly", "webSearch.allowedProviders"}},
		{"deleted", "", []string{"openaiSearchProviders", "retrievalOnly", "searchRouting", "webSearch", "workflow"}},
		{"unreadable", "{", []string{"cannot be read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := healthy(t)
			put(t, filepath.Join(a.Dir, "settings.json"), `{"packages": ["bushi/package", "npm:pi-web-access"]}`)
			put(t, filepath.Join(a.Dir, "bushi", "manifest.json"), `{"schema":3,"runtime":"pi","companions":["pi-web-access"]}`)
			if tc.settings != "" {
				put(t, filepath.Join(a.Dir, "web-search.json"), tc.settings)
			}
			f := findingOf(t, a, "pi-web-limits")
			if (f.Level == check.OK) != (tc.gaps == nil) || f.Level == check.Fail {
				t.Errorf("finding = %s %s, want gaps %v", f.Level, f.Text(), tc.gaps)
			}
			if !strings.Contains(f.Message, strings.Join(tc.gaps, ", ")) {
				t.Errorf("message %q does not name %v", f.Message, tc.gaps)
			}
		})
	}
}

func TestDoctorWarnsWhenPiWebAccessCannotFollowATilde(t *testing.T) {
	a := healthy(t)
	a.EnvDir = "~/pi"
	put(t, filepath.Join(a.Dir, "settings.json"), `{"packages": ["bushi/package", "npm:pi-web-access"]}`)
	put(t, filepath.Join(a.Dir, "bushi", "manifest.json"), `{"schema":3,"runtime":"pi","companions":["pi-web-access"]}`)
	put(t, filepath.Join(a.Dir, "web-search.json"), webLimits)
	if f := findingOf(t, a, "pi-web-limits"); f.Level != check.Warn || !strings.Contains(f.Text(), "PI_CODING_AGENT_DIR") {
		t.Errorf("finding = %s %s, want a warning about the ~", f.Level, f.Text())
	}
}
