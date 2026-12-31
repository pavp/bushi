package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bushi"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(dir), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func intp(n int) *int { return &n }

func TestMissingConfigResolvesToDefaults(t *testing.T) {
	c, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Resolve(nil); got != content.DefaultThresholds {
		t.Errorf("Resolve = %+v, want defaults", got)
	}
	if c.OptedOut(OptOutContext7) {
		t.Error("context7 opted out without a config")
	}
}

func TestPrecedenceFrontmatterThenConfigThenDefault(t *testing.T) {
	dir := writeConfig(t, `{"schema": 2, "thresholds": {"sliceBudget": 600, "sequentialLookups": 7, "taskLogEntries": 50}}`)
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := c.Resolve(&Thresholds{SliceBudget: intp(800)})
	want := content.DefaultThresholds
	want.SliceBudget = 800
	want.SequentialLookups = 7
	want.TaskLogEntries = 50
	if got != want {
		t.Errorf("Resolve = %+v, want %+v", got, want)
	}
}

func TestExplorerMaxTurnsOverrideResolves(t *testing.T) {
	c, err := Load(writeConfig(t, `{"schema": 6, "thresholds": {"explorerMaxTurns": 80}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := content.DefaultThresholds
	want.ExplorerMaxTurns = 80
	if got := c.Resolve(nil); got != want {
		t.Errorf("Resolve = %+v, want %+v", got, want)
	}
}

func TestReviewTextLinesOverrideResolves(t *testing.T) {
	c, err := Load(writeConfig(t, `{"schema": 10, "thresholds": {"reviewTextLines": 25}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := content.DefaultThresholds
	want.ReviewTextLines = 25
	if got := c.Resolve(nil); got != want {
		t.Errorf("Resolve = %+v, want %+v", got, want)
	}
}

func TestLoadRejectsWhatItCannotUnderstand(t *testing.T) {
	cases := map[string]struct {
		body string
		want error
		msg  string
	}{
		"malformed":     {`{"schema": 1,`, ErrInvalid, ""},
		"unknown key":   {`{"schema": 1, "thresholds": {"sliceBudegt": 600}}`, ErrInvalid, "sliceBudegt"},
		"out of range":  {`{"schema": 1, "thresholds": {"sliceBudget": 0}}`, ErrInvalid, "sliceBudget must be at least 1"},
		"wrong type":    {`{"schema": 1, "thresholds": {"sliceBudget": "400"}}`, ErrInvalid, ""},
		"unknown opt":   {`{"schema": 1, "optOuts": ["engram-typo"]}`, ErrInvalid, "engram-typo"},
		"no schema":     {`{"optOuts": ["context7"]}`, ErrInvalid, "schema"},
		"trailing data": {`{"schema": 1} {}`, ErrInvalid, "after top-level value"},
		"newer schema":  {`{"schema": 12, "future": true}`, ErrNewerSchema, ""},
		"unknown mode":  {`{"schema": 5, "permissionMode": "yolo"}`, ErrInvalid, "yolo"},
		"bad control":   {`{"schema": 8, "controls": {"commit-typo": "notice"}}`, ErrInvalid, "commit-typo"},
		"bad level":     {`{"schema": 8, "controls": {"plan-gate": "warn"}}`, ErrInvalid, "block, notice, off"},
		"unknown agent": {`{"schema": 3, "agents": {"bushi-nobody": {"model": "opus"}}}`, ErrInvalid, "bushi-nobody"},
		"empty agent":   {`{"schema": 3, "agents": {"bushi-writer": {}}}`, ErrInvalid, "bushi-writer"},
		"unsafe model":  {`{"schema": 3, "agents": {"bushi-writer": {"model": "opus\nmodel: haiku"}}}`, ErrInvalid, "model"},
		"comment model": {`{"schema": 3, "agents": {"bushi-writer": {"model": "opus #x"}}}`, ErrInvalid, "model"},
		"inherit model": {`{"schema": 3, "agents": {"bushi-writer": {"model": "inherit"}}}`, ErrInvalid, "bushi config reset"},
		"unknown level": {`{"schema": 3, "agents": {"bushi-writer": {"effort": "ultra"}}}`, ErrInvalid, "ultra"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tc.body))
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if !strings.Contains(err.Error(), tc.msg) {
				t.Errorf("err = %q, want it to mention %q", err, tc.msg)
			}
		})
	}
}

func TestNewerSchemaNamesTheFileAndTheSchemas(t *testing.T) {
	dir := writeConfig(t, `{"schema": 12}`)
	_, err := Load(dir)
	want := Path(dir) + " has schema 12, this bushi reads up to 11"
	if !errors.Is(err, ErrNewerSchema) || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want it to mention %q", err, want)
	}
}

func TestSaveSkipsAnAllDefaultConfig(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, &Config{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Path(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("default config written: %v", err)
	}
}

func TestOptOutPersistsAndClears(t *testing.T) {
	dir := t.TempDir()
	c, _ := Load(dir)
	if err := c.SetOptOut(OptOutContext7, true); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, c); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("config mode = %o, want 600", info.Mode().Perm())
	}
	got, err := Load(dir)
	if err != nil || !got.OptedOut(OptOutContext7) {
		t.Fatalf("reloaded opt-out = %v, err %v", got, err)
	}

	if err := got.SetOptOut(OptOutContext7, false); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, got); err != nil {
		t.Fatal(err)
	}
	again, err := Load(dir)
	if err != nil || again.OptedOut(OptOutContext7) {
		t.Errorf("cleared opt-out still set: %v, err %v", again, err)
	}
}

func TestSetOptOutRejectsUnknownNames(t *testing.T) {
	if err := (&Config{}).SetOptOut("telemetry", true); err == nil {
		t.Error("unknown opt-out accepted")
	}
}

func TestAgentOverridePersistsAndResets(t *testing.T) {
	dir := t.TempDir()
	c, _ := Load(dir)
	want := AgentOverride{Model: "claude-opus-5-5[1m]", Effort: "high"}
	if err := c.SetAgent("bushi-verifier", want); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Schema != 11 || got.Agents["bushi-verifier"] != want {
		t.Fatalf("reloaded = %+v, want schema 11 and %+v", got, want)
	}

	if err := got.ResetAgent("bushi-verifier"); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, got); err != nil {
		t.Fatal(err)
	}
	again, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := again.Agents["bushi-verifier"]; ok {
		t.Errorf("reset override still present: %+v", again.Agents)
	}
}

func TestBuiltinAgentOverridePersistsAndResets(t *testing.T) {
	dir := t.TempDir()
	c, _ := Load(dir)
	want := AgentOverride{Model: "sonnet", Effort: "high"}
	if err := c.SetAgent("general-purpose", want); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Schema != 11 || got.Agents["general-purpose"] != want {
		t.Fatalf("reloaded = %+v, want schema 11 and %+v", got, want)
	}
	if err := got.ResetAgent("general-purpose"); err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Agents["general-purpose"]; ok {
		t.Errorf("reset override still present: %+v", got.Agents)
	}
}

func TestSetAgentTakesTheModelIDsProvidersUse(t *testing.T) {
	for _, model := range []string{"cloudflare-workers-ai/@cf/meta/llama-3.1-8b", "openrouter/~anthropic/claude-opus", "google-vertex/claude-opus-4-1@20250805", "opus[1m]"} {
		dir := writeConfig(t, `{"schema": 10}`)
		c := &Config{}
		if err := c.SetAgent("bushi-writer", AgentOverride{Model: model, Effort: "high"}); err != nil {
			t.Errorf("SetAgent refuses %q: %v", model, err)
			continue
		}
		if err := Save(dir, c); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(dir); err != nil || got.Agents["bushi-writer"].Model != model {
			t.Errorf("%q loads as %+v, %v", model, got, err)
		}
	}
}

func TestSetAgentRejectsWhatLoadWouldReject(t *testing.T) {
	cases := map[string]struct {
		agent string
		o     AgentOverride
	}{
		"unknown agent":     {"bushi-nobody", AgentOverride{Model: "opus"}},
		"prefixed built-in": {"bushi-general-purpose", AgentOverride{Model: "opus"}},
		"empty built-in":    {"general-purpose", AgentOverride{}},
		"empty":             {"bushi-writer", AgentOverride{}},
		"inherit":           {"bushi-writer", AgentOverride{Model: "inherit"}},
		"unsafe model":      {"bushi-writer", AgentOverride{Model: "op us"}},
		"YAML's null":       {"bushi-writer", AgentOverride{Model: "~"}},
		"YAML's reserved @": {"bushi-writer", AgentOverride{Model: "@cf/x"}},
		"unknown level":     {"bushi-writer", AgentOverride{Effort: "ultra"}},
		"unsafe level":      {"bushi-writer", AgentOverride{Model: "acme/x", Effort: "a b"}},
		"level of no model": {"bushi-writer", AgentOverride{Model: "opus", Effort: "minimal"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := &Config{}
			if err := c.SetAgent(tc.agent, tc.o); err == nil {
				t.Errorf("SetAgent(%q, %+v) accepted", tc.agent, tc.o)
			}
			if len(c.Agents) != 0 {
				t.Errorf("rejected override stored: %+v", c.Agents)
			}
		})
	}
}

func TestAutoCompactWindowFallback(t *testing.T) {
	c, err := Load(t.TempDir())
	if err != nil || c.AutoCompactWindowTokens() != 967_000 {
		t.Errorf("default fallback = %d, %v; want 967000", c.AutoCompactWindowTokens(), err)
	}
	c, err = Load(writeConfig(t, `{"schema": 4, "thresholds": {"autoCompactWindowTokensK": 200}}`))
	if err != nil || c.AutoCompactWindowTokens() != 200_000 {
		t.Errorf("configured fallback = %v, %v; want 200000", c, err)
	}
	if c.Resolve(nil) != content.DefaultThresholds {
		t.Error("the window fallback changed the rendered thresholds")
	}
	if _, err := Load(writeConfig(t, `{"schema": 4, "thresholds": {"autoCompactWindowTokensK": 99}}`)); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "autoCompactWindowTokensK must be at least 100") {
		t.Errorf("a window under Claude Code's minimum: %v", err)
	}
	if _, err := Load(writeConfig(t, `{"schema": 4, "thresholds": {"autoCompactWindowTokensK": 1001}}`)); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "autoCompactWindowTokensK must be at most 1000") {
		t.Errorf("a window over Claude Code's maximum: %v", err)
	}
}

func TestLoadRejectsAKeyNewerThanTheDeclaredSchema(t *testing.T) {
	cases := map[string]struct{ body, msg string }{
		"M7 threshold at schema 1":     {`{"schema": 1, "thresholds": {"taskLogEntries": 50}}`, "thresholds.taskLogEntries needs schema 2 or later, but the file declares schema 1; set \"schema\": 11"},
		"agents at schema 2":           {`{"schema": 2, "agents": {"bushi-writer": {"model": "opus"}}}`, "agents needs schema 3 or later, but the file declares schema 2"},
		"M13 threshold at schema 3":    {`{"schema": 3, "thresholds": {"autoCompactWindowTokensK": 200}}`, "thresholds.autoCompactWindowTokensK needs schema 4 or later, but the file declares schema 3"},
		"permissionMode at schema 4":   {`{"schema": 4, "permissionMode": "auto"}`, "permissionMode needs schema 5 or later, but the file declares schema 4"},
		"explorerMaxTurns at schema 5": {`{"schema": 5, "thresholds": {"explorerMaxTurns": 80}}`, "thresholds.explorerMaxTurns needs schema 6 or later, but the file declares schema 5"},
		"bushi-reviewer at schema 8":   {`{"schema": 8, "agents": {"bushi-reviewer": {"model": "sonnet"}}}`, "agents.bushi-reviewer needs schema 9 or later, but the file declares schema 8"},
		"reviewTextLines at schema 9":  {`{"schema": 9, "thresholds": {"reviewTextLines": 20}}`, "thresholds.reviewTextLines needs schema 10 or later, but the file declares schema 9"},
		"general at schema 10":         {`{"schema": 10, "agents": {"general": {"model": "acme/x"}}}`, "agents.general needs schema 11 or later, but the file declares schema 10"},
		"general-purpose at schema 6":  {`{"schema": 6, "agents": {"general-purpose": {"model": "sonnet"}}}`, "agents.general-purpose needs schema 7 or later, but the file declares schema 6"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tc.body))
			if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.msg) {
				t.Errorf("err = %v, want ErrInvalid mentioning %q", err, tc.msg)
			}
		})
	}
}

func TestLoadAcceptsKeysAtOrBelowTheDeclaredSchema(t *testing.T) {
	for _, body := range []string{
		`{"schema": 1, "thresholds": {"sliceBudget": 600}, "optOuts": ["context7"]}`,
		`{"schema": 2, "thresholds": {"taskLogEntries": 50}}`,
		`{"schema": 4, "thresholds": {"autoCompactWindowTokensK": 200}, "agents": {"bushi-writer": {"model": "opus"}}}`,
		`{"schema": 5, "permissionMode": "acceptEdits"}`,
		`{"schema": 6, "thresholds": {"explorerMaxTurns": 80}}`,
		`{"schema": 7, "agents": {"general-purpose": {"model": "sonnet", "effort": "high"}, "bushi-writer": {"model": "opus"}}}`,
		`{"schema": 8, "controls": {"plan-gate": "notice", "push-scope": "off", "commit-secrets": "block"}}`,
		`{"schema": 8, "controls": {"push-delete-branch": "block", "publish-unverified": "block"}}`,
	} {
		if _, err := Load(writeConfig(t, body)); err != nil {
			t.Errorf("Load(%s) = %v", body, err)
		}
	}
}

func TestAnUnknownKeyNamesUpgradeAsACause(t *testing.T) {
	_, err := Load(writeConfig(t, `{"schema": 4, "thresholds": {"someFutureKey": 1}}`))
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "someFutureKey") || !strings.Contains(err.Error(), "upgrade bushi") {
		t.Errorf("err = %v, want the key and \"upgrade bushi\"", err)
	}
}

func TestTheSchemaAKeyArrivedWithIsItsBoundary(t *testing.T) {
	cases := map[string]struct{ body, msg string }{
		"taskDocTokensK at schema 1": {`{"schema": 1, "thresholds": {"taskDocTokensK": 30}}`, "thresholds.taskDocTokensK needs schema 2 or later, but the file declares schema 1"},
		"taskNotesLines at schema 1": {`{"schema": 1, "thresholds": {"taskNotesLines": 40}}`, "thresholds.taskNotesLines needs schema 2 or later, but the file declares schema 1"},
		"controls at schema 7":       {`{"schema": 7, "controls": {"plan-gate": "off"}}`, "controls needs schema 8 or later, but the file declares schema 7"},
		"agents at schema 3":         {`{"schema": 3, "agents": {"bushi-writer": {"model": "opus"}}}`, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tc.body))
			if tc.msg == "" {
				if err != nil {
					t.Errorf("Load(%s) = %v", tc.body, err)
				}
				return
			}
			if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tc.msg) {
				t.Errorf("err = %v, want ErrInvalid mentioning %q", err, tc.msg)
			}
		})
	}
}
