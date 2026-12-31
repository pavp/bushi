package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/install"
)

func TestConfigSetAndResetGeneralPurpose(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
		t.Fatalf("install exit %d: %s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"config", "set", "general-purpose", "--model", "sonnet", "--effort", "high"}, &stdout, &stderr); code != 0 {
		t.Fatalf("config set exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "general-purpose: model sonnet, effort high") {
		t.Errorf("config set output lacks the result:\n%s", stdout.String())
	}
	cfg, _ := os.ReadFile(filepath.Join(dir, "bushi", "config.json"))
	if !bytes.Contains(cfg, []byte(`"general-purpose": {`)) || !bytes.Contains(cfg, []byte(`"schema": 11`)) {
		t.Errorf("config lacks the general-purpose override at schema 11:\n%s", cfg)
	}
	if _, err := os.Stat(filepath.Join(dir, "agents", "general-purpose.md")); err == nil {
		t.Error("config set wrote an agent file for the built-in general-purpose")
	}

	stderr.Reset()
	if code := run([]string{"config", "set", "general-purpose", "--model", "sonnet"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "needs an effort") {
		t.Errorf("pinned model without effort: exit %d, stderr %q", code, stderr.String())
	}

	stderr.Reset()
	if code := run([]string{"config", "set", "general-purpose", "--model", "claude-opus-5-5", "--effort", "high"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "model alias") {
		t.Errorf("full model ID for a built-in: exit %d, stderr %q", code, stderr.String())
	}

	stdout.Reset()
	if code := run([]string{"config", "reset", "general-purpose"}, &stdout, &stderr); code != 0 {
		t.Fatalf("config reset exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "general-purpose: inherits the session model and effort") {
		t.Errorf("config reset output:\n%s", stdout.String())
	}
	if cfg, _ := os.ReadFile(filepath.Join(dir, "bushi", "config.json")); bytes.Contains(cfg, []byte("general-purpose")) {
		t.Errorf("reset left the override:\n%s", cfg)
	}
}

func TestConfigSetAndReset(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	verifier := filepath.Join(dir, "agents", "bushi-verifier.md")
	var stdout, stderr bytes.Buffer

	if code := run([]string{"config", "set", "verifier", "--effort", "low"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "run bushi install first") {
		t.Fatalf("config set before install: exit %d, stderr %q", code, stderr.String())
	}
	if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
		t.Fatalf("install exit %d: %s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"config", "set", "verifier", "--model", "opus", "--effort", "high"}, &stdout, &stderr); code != 0 {
		t.Fatalf("config set exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "agent.bushi-verifier") || !strings.Contains(stdout.String(), "bushi-verifier: model opus, effort high") {
		t.Errorf("config set output lacks the plan or the result:\n%s", stdout.String())
	}
	if got, _ := os.ReadFile(verifier); !bytes.Contains(got, []byte("model: opus\neffort: high\n---")) {
		t.Errorf("verifier not pinned:\n%s", got)
	}

	stderr.Reset()
	if code := run([]string{"config", "set", "bushi-writer", "--model", "sonnet"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "needs an effort") {
		t.Errorf("pinned model without effort: exit %d, stderr %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"config", "set", "nobody", "--effort", "low"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "unknown agent") {
		t.Errorf("unknown agent: exit %d, stderr %q", code, stderr.String())
	}

	stdout.Reset()
	if code := run([]string{"config", "reset", "verifier"}, &stdout, &stderr); code != 0 {
		t.Fatalf("config reset exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "bushi-verifier: inherits the session model and effort") {
		t.Errorf("config reset output:\n%s", stdout.String())
	}
	if got, _ := os.ReadFile(verifier); bytes.Contains(got, []byte("model:")) {
		t.Errorf("reset left the model pinned:\n%s", got)
	}
}

// fakeOpenCode puts an opencode on PATH that offers one model, and returns a config directory Bushi is installed in.
func fakeOpenCode(t *testing.T) string {
	t.Helper()
	bin, dir := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(bin, "opencode"), `#!/bin/sh
case "$1" in
--version) echo "opencode v2.6.7" ;;
api) echo '{"data":[{"id":"x","providerID":"acme","type":"chat","enabled":true,"variants":[{"id":"minimal"},{"id":"high"}]}]}' ;;
esac
`)
	if err := os.Chmod(filepath.Join(bin, "opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("OPENCODE_CONFIG_DIR", dir)
	if err := operations.Install(install.Options{RuntimeID: "opencode", Out: io.Discard}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestConfigSetForOneRuntimeLeavesTheOtherAsItWas(t *testing.T) {
	claudeDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	dir := fakeOpenCode(t)
	config := func(args ...string) (string, string, int) {
		var stdout, stderr bytes.Buffer
		code := run(append([]string{"config"}, args...), &stdout, &stderr)
		return stdout.String(), stderr.String(), code
	}
	read := func(path ...string) string {
		data, _ := os.ReadFile(filepath.Join(path...))
		return string(data)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
		t.Fatalf("install exit %d: %s", code, stderr.String())
	}
	if _, errOut, code := config("set", "writer", "--model", "opus", "--effort", "high"); code != 0 {
		t.Fatalf("config set on Claude Code: exit %d, %s", code, errOut)
	}
	claudeConfig, claudeWriter := read(claudeDir, "bushi", "config.json"), read(claudeDir, "agents", "bushi-writer.md")

	for _, args := range [][]string{
		{"set", "writer", "--runtime", "opencode", "--model", "acme/x#minimal"},
		{"set", "writer", "--runtime", "opencode", "--model", "acme/x", "--effort", "minimal"},
	} {
		out, errOut, code := config(args...)
		if code != 0 || !strings.Contains(out, "bushi-writer: model acme/x, effort minimal") || strings.Contains(out, "warning") {
			t.Errorf("config %v: exit %d, %s%s", args, code, out, errOut)
		}
		if got := read(dir, "agents", "bushi-writer.md"); !strings.Contains(got, "\nmodel: acme/x#minimal\n") {
			t.Errorf("config %v left the agent as\n%s", args, got)
		}
	}
	if out, _, code := config("set", "writer", "--runtime", "opencode", "--model", "acme/typed"); code != 0 || !strings.Contains(out, "not in the catalog") {
		t.Errorf("a model OpenCode does not list: exit %d, %s; want it written with a warning", code, out)
	}
	for _, tt := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"set", "writer", "--runtime", "opencode", "--model", "opus", "--effort", "high"}, 1, "provider/model"},
		{[]string{"set", "general-purpose", "--runtime", "opencode", "--model", "acme/x"}, 1, "Claude Code"},
		{[]string{"set", "general", "--runtime", "opencode", "--model", "opus", "--effort", "high"}, 1, "provider/model"},
		{[]string{"set", "general", "--model", "opus", "--effort", "high"}, 1, "general-purpose"},
		{[]string{"set", "writer", "--runtime", "opencode", "--model", "acme/x#high", "--effort", "high"}, 2, "config set"},
		{[]string{"set", "writer", "--runtime", "other", "--model", "acme/x"}, 1, "unknown runtime"},
		{[]string{"set", "writer", "--model", "acme/x", "--effort", "minimal"}, 1, "unknown effort"},
	} {
		if _, errOut, code := config(tt.args...); code != tt.code || !strings.Contains(errOut, tt.want) {
			t.Errorf("config %v: exit %d, %q; want %d and %q", tt.args, code, errOut, tt.code, tt.want)
		}
	}
	if _, errOut, code := config("reset", "writer", "--runtime", "opencode"); code != 0 || strings.Contains(read(dir, "agents", "bushi-writer.md"), "model:") {
		t.Errorf("config reset: exit %d, %s", code, errOut)
	}
	if read(claudeDir, "bushi", "config.json") != claudeConfig || read(claudeDir, "agents", "bushi-writer.md") != claudeWriter {
		t.Error("a change on OpenCode reached Claude Code's install")
	}
}

func TestAnEffortTheOpenCodeModelLacksIsNotWritten(t *testing.T) {
	dir := fakeOpenCode(t)
	bin, err := exec.LookPath("opencode")
	if err != nil {
		t.Fatal(err)
	}
	script, _ := os.ReadFile(bin)
	writeFile(t, bin, strings.Replace(string(script), `{"data":[`, `{"data":[{"id":"plain","providerID":"acme","type":"chat","enabled":true},`, 1))
	agent, stored := filepath.Join(dir, "agents", "bushi-writer.md"), filepath.Join(dir, "bushi", "config.json")
	bushi := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if code := run(args, &out, &out); code != 0 {
			t.Fatalf("%v: exit %d, %s", args, code, out.String())
		}
		return out.String()
	}
	read := func(path string) string {
		data, _ := os.ReadFile(path)
		return string(data)
	}
	check := func(after, out string) {
		t.Helper()
		if !strings.Contains(out, `"high" is ignored`) {
			t.Errorf("%s does not say the effort is ignored: %s", after, out)
		}
		if got := read(agent); !strings.Contains(got, "\nmodel: acme/plain\n") {
			t.Errorf("%s left the agent as\n%s", after, got)
		}
		if got := read(stored); !strings.Contains(got, "acme/plain") || strings.Contains(got, "high") {
			t.Errorf("%s left the config as %s", after, got)
		}
	}
	out := bushi("config", "set", "writer", "--runtime", "opencode", "--model", "acme/plain#high")
	check("config set", out)
	if !strings.Contains(out, "bushi-writer: model acme/plain, no effort setting") {
		t.Errorf("config set reports %s", out)
	}
	// What an older bushi saved.
	writeFile(t, stored, `{"schema":10,"agents":{"bushi-writer":{"model":"acme/plain","effort":"high"}}}`)
	check("install", bushi("install", "--runtime", "opencode"))
	if out := bushi("install", "--runtime", "opencode"); strings.Contains(out, "ignored") {
		t.Errorf("a second install still warns: %s", out)
	}
	bushi("config", "set", "writer", "--runtime", "opencode", "--model", "acme/typed", "--effort", "high")
	if got := read(agent); !strings.Contains(got, "\nmodel: acme/typed#high\n") {
		t.Errorf("a model OpenCode does not list lost its effort:\n%s", got)
	}
}

func TestConfigSetGeneralReachesTheOpenCodePlugin(t *testing.T) {
	dir := fakeOpenCode(t)
	bushi := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(append(args, "--runtime", "opencode"), &stdout, &stderr); code != 0 {
			t.Fatalf("%v: exit %d, %s", args, code, stderr.String())
		}
		return stdout.String()
	}
	settings := func() string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "plugins", "bushi", "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	want := `"general":{"providerID":"acme","id":"x","variant":"minimal"}`
	if out := bushi("config", "set", "general", "--model", "acme/x#minimal"); !strings.Contains(out, "general: model acme/x, effort minimal") {
		t.Errorf("config set reports %s", out)
	}
	if got := settings(); !strings.Contains(got, want) {
		t.Errorf("config set left the plugin's settings as %s, want %s", got, want)
	}
	bushi("install")
	if got := settings(); !strings.Contains(got, want) {
		t.Errorf("an install dropped the model: %s", got)
	}
	bushi("config", "set", "general", "--model", "acme/y/z")
	if got := settings(); !strings.Contains(got, `"general":{"providerID":"acme","id":"y/z"}`) {
		t.Errorf("a model ID with a slash left the plugin's settings as %s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "agents", "general.md")); err == nil {
		t.Error("config set wrote an agent file for OpenCode's own agent")
	}
	if out := bushi("config", "reset", "general"); !strings.Contains(out, "general: inherits the session model") {
		t.Errorf("config reset reports %s", out)
	}
	if got := settings(); strings.Contains(got, "general") {
		t.Errorf("config reset left the plugin's settings as %s", got)
	}
}

func TestConfigSetGeneralSaysWhenAHandEditedPluginKeepsTheOldModel(t *testing.T) {
	dir := fakeOpenCode(t)
	settings := filepath.Join(dir, "plugins", "bushi", "settings.json")
	data, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), "{", "{ ", 1)
	writeFile(t, settings, edited)
	set := func(agent string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run([]string{"config", "set", agent, "--runtime", "opencode", "--model", "acme/x"}, &stdout, &stderr); code != 0 {
			t.Fatalf("config set %s: exit %d, %s", agent, code, stderr.String())
		}
		return stdout.String()
	}
	if out := set("writer"); strings.Contains(out, "override not applied") {
		t.Errorf("the writer has its own file, yet:\n%s", out)
	}
	if out := set("general"); !strings.Contains(out, "general override not applied: ") || !strings.Contains(out, settings+" was changed by hand") {
		t.Errorf("config set does not say the plugin keeps the old model:\n%s", out)
	}
	if got, _ := os.ReadFile(settings); string(got) != edited {
		t.Errorf("the hand-edited file was rewritten: %s", got)
	}
}
