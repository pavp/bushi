package pi

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

const (
	webSettingsFile = "web-search.json"
	webSettingsID   = "web-search"
)

// webLimits keep pi-web-access to keyless search, on Parallel when Exa's free tier refuses: without them it prefers the user's ChatGPT login and
// calls models to summarize.
const webLimits = `{
  "searchRouting": {
    "providers": ["exa", "parallel-mcp"],
    "fallbackOn": ["transient", "quota", "network", "invalid-response"]
  },
  "webSearch": { "allowedProviders": ["exa", "parallel-mcp"] },
  "openaiSearchProviders": [],
  "retrievalOnly": true,
  "workflow": "none"
}
`

// WebSettingsPath is the web-search.json pi-web-access reads for the agent directory dir, by its own
// lookup, which consults XDG_CONFIG_HOME and an older place unless PI_CODING_AGENT_DIR is set.
func WebSettingsPath(getenv func(string) string, home, dir string) string {
	path := filepath.Join(dir, webSettingsFile)
	if getenv("PI_CODING_AGENT_DIR") != "" {
		return path
	}
	if xdg := getenv("XDG_CONFIG_HOME"); xdg != "" {
		path = filepath.Join(xdg, "pi", webSettingsFile)
	}
	legacy := filepath.Join(home, ".pi", webSettingsFile)
	if !exists(path) && exists(legacy) {
		return legacy
	}
	return path
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (a Adapter) webSettings() string {
	if a.WebSettings != "" {
		return a.WebSettings
	}
	return filepath.Join(a.Dir, webSettingsFile)
}

// webSettingsSeed is added once: the user may change or delete it for good.
func (a Adapter) webSettingsSeed() plan.Desired {
	seed := file(webSettingsID, a.webSettings(), webLimits)
	seed.SeedIf = func([]byte) bool { return true }
	return seed
}

// limitsWeb is false for a pi-web-access the user had before Bushi, whose settings are theirs.
func (a Adapter) limitsWeb() bool {
	web := a.Companions()[0]
	m, err := manifest.Load(a.Dir)
	if err != nil {
		return !web.Present
	}
	return !web.Present || slices.Contains(m.Companions, web.ID) ||
		slices.ContainsFunc(m.Known(), func(e manifest.Entry) bool { return e.ID == webSettingsID })
}

// webLimitsFindings reports the limits that no longer hold, whoever wrote the file.
func (a Adapter) webLimitsFindings() []check.Finding {
	const id = "pi-web-limits"
	if !a.Companions()[0].Present || !a.limitsWeb() {
		return nil
	}
	if strings.HasPrefix(a.EnvDir, "~") {
		return []check.Finding{finding(id, check.Warn, "PI_CODING_AGENT_DIR is "+a.EnvDir+", and pi-web-access does not expand the ~, so it ignores the limits Bushi set", "write that directory in full in PI_CODING_AGENT_DIR")}
	}
	path := a.webSettings()
	var want, have map[string]any
	json.Unmarshal([]byte(webLimits), &want)
	if data, err := os.ReadFile(path); !os.IsNotExist(err) {
		if err == nil {
			err = json.Unmarshal(data, &have)
		}
		if err != nil {
			return []check.Finding{finding(id, check.Warn, fmt.Sprintf("%s cannot be read (%v), so web access may not work", path, err), "fix that file")}
		}
	}
	if gaps := missingSettings("", want, have); len(gaps) > 0 {
		return []check.Finding{finding(id, check.Warn,
			fmt.Sprintf("%s does not limit web access as Bushi sets it (%s), so searches may use your Pi login, other providers or a model", path, strings.Join(gaps, ", ")),
			"to limit it again, set in that file: "+strings.Join(strings.Fields(webLimits), " "))}
	}
	return []check.Finding{finding(id, check.OK, "web access searches only with Exa and Parallel, without your Pi login or a model", "")}
}

// missingSettings names the settings of want that have lacks or sets otherwise, sorted.
func missingSettings(prefix string, want, have map[string]any) []string {
	var out []string
	for key, value := range want {
		nested, isMap := value.(map[string]any)
		haveNested, both := have[key].(map[string]any)
		switch {
		case isMap && both:
			out = append(out, missingSettings(prefix+key+".", nested, haveNested)...)
		case !reflect.DeepEqual(value, have[key]):
			out = append(out, prefix+key)
		}
	}
	slices.Sort(out)
	return out
}
