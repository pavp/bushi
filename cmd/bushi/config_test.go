package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
