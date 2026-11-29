package install

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const postCommand = "/opt/bin/bushi hook post-tool-use"

func seedPostToolUse(t *testing.T, opts Options, entry string) string {
	t.Helper()
	path := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"hooks":{"PostToolUse":[`+entry+`]}}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func postEntry(t *testing.T, path string) map[string]any {
	t.Helper()
	_, raw, ok, err := findElement(read(t, path), []string{"hooks", "PostToolUse"}, postCommand)
	if err != nil || !ok {
		t.Fatalf("no PostToolUse entry runs %s (%v):\n%s", postCommand, err, read(t, path))
	}
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func foreignFinding(opts Options) string {
	for _, f := range Check(opts.Adapter, opts.BushiPath) {
		if strings.HasPrefix(f.Message, "settings.hooks.PostToolUse (") && strings.Contains(f.Message, "does not own") {
			return f.Message
		}
	}
	return ""
}

func TestAHandWrittenBushiHookIsTakenOverAndRestoredOnUninstall(t *testing.T) {
	opts := setup(t)
	original := `{"matcher":"Write|Edit","hooks":[{"type":"command","command":"` + postCommand + `"}]}`
	path := seedPostToolUse(t, opts, original)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := postEntry(t, path); !reflect.DeepEqual(got, decode(t, `{"matcher":"Write|Edit","hooks":[{"type":"command","command":"`+postCommand+`","timeout":5}]}`)) {
		t.Errorf("install did not take the entry over: %v", got)
	}
	if got := hookCommands(t, opts.Adapter.ConfigDir(), "PostToolUse"); len(slices.DeleteFunc(slices.Clone(got), func(c string) bool { return c != postCommand })) != 1 {
		t.Errorf("the hook runs twice: %q", got)
	}
	if msg := foreignFinding(opts); msg != "" {
		t.Errorf("doctor still reports the entry foreign: %s", msg)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := postEntry(t, path); !reflect.DeepEqual(got, decode(t, original)) {
		t.Errorf("uninstall did not restore the hand-written entry: %v", got)
	}
}

func TestAHookEntryMixingAUserCommandWithBushisStaysForeign(t *testing.T) {
	opts := setup(t)
	original := `{"matcher":"Write|Edit","hooks":[{"type":"command","command":"/u/fmt"},{"type":"command","command":"` + postCommand + `"}]}`
	path := seedPostToolUse(t, opts, original)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := postEntry(t, path); !reflect.DeepEqual(got, decode(t, original)) {
		t.Errorf("install changed the user's entry: %v", got)
	}
	if foreignFinding(opts) == "" {
		t.Error("doctor does not report the user's entry as foreign")
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := postEntry(t, path); !reflect.DeepEqual(got, decode(t, original)) {
		t.Errorf("uninstall changed the user's entry: %v", got)
	}
}

func TestAHandWrittenEntryRunningTwoBushiHooksIsTakenOverOnceAndRestoredOnce(t *testing.T) {
	opts := setup(t)
	out := &bytes.Buffer{}
	opts.Out = out
	original := `{"matcher":"*","hooks":[{"type":"command","command":"` + postCommand + `"},{"type":"command","command":"/opt/bin/bushi hook post-tool-use-agent"}]}`
	path := seedPostToolUse(t, opts, original)
	before := decode(t, string(read(t, path)))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, line := range strings.Split(out.String(), "\n") {
		if f := strings.Fields(line); len(f) >= 2 {
			states[f[1]] = f[0]
		}
	}
	if got := states["settings.hooks.PostToolUse"]; got != "overwrite" {
		t.Errorf("settings.hooks.PostToolUse: %q, want overwrite", got)
	}
	if got := states["settings.hooks.PostToolUse.Agent"]; got != "create" {
		t.Errorf("settings.hooks.PostToolUse.Agent: %q, want create", got)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := decode(t, string(read(t, path))); !reflect.DeepEqual(got, before) {
		t.Errorf("uninstall did not restore the original settings:\n%s", read(t, path))
	}
}
