package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if !bytes.Contains(cfg, []byte(`"general-purpose": {`)) || !bytes.Contains(cfg, []byte(`"schema": 8`)) {
		t.Errorf("config lacks the general-purpose override at schema 8:\n%s", cfg)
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
	if code := run([]string{"config", "set", "reviewer", "--effort", "low"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "unknown agent") {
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
