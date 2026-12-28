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
	return seedHook(t, opts, "PostToolUse", entry)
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
	t.Parallel()
	opts := setup(t)
	original := `{"matcher":"Write|Edit","hooks":[{"type":"command","command":"` + postCommand + `"}]}`
	path := seedPostToolUse(t, opts, original)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := postEntry(t, path); !reflect.DeepEqual(got, decode(t, `{"matcher":"Edit|Write|NotebookEdit","hooks":[{"type":"command","command":"`+postCommand+`","timeout":5}]}`)) {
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
	t.Parallel()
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
	t.Parallel()
	opts := setup(t)
	out := &bytes.Buffer{}
	opts.Out = out
	original := `{"matcher":"*","hooks":[{"type":"command","command":"` + postCommand + `"},{"type":"command","command":"/opt/bin/bushi hook post-tool-use-agent"}]}`
	path := seedPostToolUse(t, opts, original)
	before := decode(t, string(read(t, path)))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	states := installStates(out.String())
	if got := states["settings.hooks.PostToolUse"]; got != "overwrite" {
		t.Errorf("settings.hooks.PostToolUse: %q, want overwrite", got)
	}
	if got, ok := states["settings.hooks.PostToolUse.Agent"]; ok {
		t.Errorf("the retired settings.hooks.PostToolUse.Agent was planned: %q", got)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := decode(t, string(read(t, path))); !reflect.DeepEqual(got, before) {
		t.Errorf("uninstall did not restore the original settings:\n%s", read(t, path))
	}
}

func seedHook(t *testing.T, opts Options, event, entry string) string {
	t.Helper()
	path := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"hooks":{"`+event+`":[`+entry+`]}}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func installStates(out string) map[string]string {
	states := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) >= 2 {
			states[f[1]] = f[0]
		}
	}
	return states
}

func bushiEntry(commands ...string) string {
	hooks := make([]string, len(commands))
	for i, c := range commands {
		hooks[i] = `{"type":"command","command":"/opt/bin/bushi hook ` + c + `"}`
	}
	return `{"matcher":"*","hooks":[` + strings.Join(hooks, ",") + `]}`
}

func TestHandWrittenMultiCommandEntriesAreTakenOverOnceAndRestoredOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, event string
		commands    []string
		want        map[string]string
	}{
		{
			name:     "PostToolUse with two Bushi hooks",
			event:    "PostToolUse",
			commands: []string{"post-tool-use", "post-tool-use-bash"},
			want: map[string]string{
				"settings.hooks.PostToolUse":      "overwrite",
				"settings.hooks.PostToolUse.Bash": "create",
			},
		},
		{
			name:     "PreToolUse with two Bushi hooks",
			event:    "PreToolUse",
			commands: []string{"pre-tool-use-bash", "pre-tool-use-agent"},
			want: map[string]string{
				"settings.hooks.PreToolUse.Bash":  "overwrite",
				"settings.hooks.PreToolUse.Agent": "create",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := setup(t)
			out := &bytes.Buffer{}
			opts.Out = out
			path := seedHook(t, opts, tc.event, bushiEntry(tc.commands...))
			before := decode(t, string(read(t, path)))
			if err := Install(opts); err != nil {
				t.Fatal(err)
			}
			states := installStates(out.String())
			for id, want := range tc.want {
				if got := states[id]; got != want {
					t.Errorf("%s: %q, want %s", id, got, want)
				}
			}
			if err := Uninstall(opts); err != nil {
				t.Fatal(err)
			}
			if got := decode(t, string(read(t, path))); !reflect.DeepEqual(got, before) {
				t.Errorf("uninstall did not restore the original settings:\n%s", read(t, path))
			}
		})
	}
}

func TestReinstallingOverATakenOverEntryChangesNothing(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	path := seedPostToolUse(t, opts, bushiEntry("post-tool-use", "post-tool-use-agent"))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	installed := read(t, path)
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if f := strings.Fields(line); len(f) == 0 || f[0] != "unchanged" {
			t.Errorf("second install printed %q, want only unchanged", line)
		}
	}
	if got := read(t, path); !bytes.Equal(got, installed) {
		t.Errorf("second install changed settings.json:\n%s\nwant:\n%s", got, installed)
	}
}
