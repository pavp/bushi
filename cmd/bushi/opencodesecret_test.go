package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const secretReason = "Bushi's list of secret files"

// openCodeCall asks OpenCode's hook event about a call with input, from a child session when child is set.
func openCodeCall(t *testing.T, event, dir, cwd string, input map[string]any, child bool) openCodeAnswer {
	t.Helper()
	in := map[string]any{"sessionID": "s1", "agent": "build", "callID": "c1", "cwd": cwd, "configDir": dir, "input": input}
	if child {
		in["sessionID"], in["parentID"], in["agent"] = "s2", "s1", "bushi-explorer"
	}
	var got openCodeAnswer
	if out := hookOut(t, jsonOf(t, in), "--runtime", "opencode", event); json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("%s gave no answer: %q", event, out)
	}
	return got
}

// secretRepo is hookRepo with a home of its own, and links that lead to a secret file and to a secret directory.
func secretRepo(t *testing.T, controls map[string]string) (repo, dir, home string) {
	t.Helper()
	repo, dir = hookRepo(t, controls)
	home = t.TempDir()
	t.Setenv("HOME", home)
	writeFile(t, filepath.Join(home, ".ssh", "id_test"), "x\n")
	writeFile(t, filepath.Join(repo, ".env"), "x\n")
	for link, target := range map[string]string{
		"link.txt": ".env", "keys": filepath.Join(home, ".ssh"), "missing.txt": "new.key", "missing2.txt": filepath.Join(home, ".ssh", "authorized_keys"),
		"hop.txt": "sub.env/.env", "sub.env/.env": filepath.Join(home, "vault.txt"), "missingdir": "secrets",
		"up.txt": "keys/../.aws/credentials", "up2.txt": "keys/../.ssh/id_test",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, link)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(repo, link)); err != nil {
			t.Fatal(err)
		}
	}
	return repo, dir, home
}

func TestOpenCodeRefusesToReadOrChangeASecretFile(t *testing.T) {
	repo, dir, home := secretRepo(t, nil)
	var alias []string
	// Only a disk that folds case, as on macOS, takes this for ~/.ssh.
	if _, err := os.Stat(filepath.Join(home, ".\u017fsh", "id_test")); err == nil {
		alias = []string{"~/.\u017fsh/id_test"}
	}
	for _, child := range []bool{false, true} {
		for _, path := range append([]string{
			".env", "sub/.env", ".ENV", ".env.local", filepath.Join(repo, ".env"), "link.txt", "keys/id_test",
			"~/.ssh/id_test", "~/.ssh", filepath.Join(home, ".ssh", "new"), "~/.credentials/a/b", "~/Library/Keychains/x",
			"~/.aws/credentials", "~/.config/gh/hosts.yml", "server.pem", "sub/a.key", "secrets/db.txt", "sub/secrets/a/b.txt", "secrets/.env.example",
			"missing.txt", "missing2.txt", "hop.txt", "up.txt", "up2.txt", "missingdir/a.txt", "\u017fecrets/db.txt", "server.\u212aey",
		}, alias...) {
			for _, event := range []string{"pre-tool-use-read", "pre-tool-use-edit"} {
				if got := openCodeCall(t, event, dir, repo, map[string]any{"path": path}, child); !got.Deny || !strings.Contains(got.Reason, secretReason) || !strings.Contains(got.Reason, "ask the user") {
					t.Errorf("child %v, %s of %s: got %+v", child, event, path, got)
				}
			}
		}
		patch := map[string]any{"patchText": "*** Begin Patch\n*** Add File: ok.txt\n+a\n*** Update File: a.txt\n*** Move to: secrets/a.txt\n*** End Patch"}
		if got := openCodeCall(t, "pre-tool-use-edit", dir, repo, patch, child); !got.Deny || !strings.Contains(got.Reason, filepath.Join("secrets", "a.txt")) {
			t.Errorf("child %v, patch: got %+v", child, got)
		}
		for _, path := range []string{"a.txt", ".env.example", "sub/.env.sample", "env.go", ".envrc", "secrets.go", "key", "pem/a.txt", "~/.aws/config", "~/.sshrc", "."} {
			for _, event := range []string{"pre-tool-use-read", "pre-tool-use-edit"} {
				if got := openCodeCall(t, event, dir, repo, map[string]any{"path": path}, child); got != (openCodeAnswer{}) {
					t.Errorf("child %v, %s of %s: got %+v, want silence", child, event, path, got)
				}
			}
		}
	}
	if got := openCodeCall(t, "pre-tool-use-read", dir, repo, map[string]any{}, false); got != (openCodeAnswer{}) {
		t.Errorf("a read without a path: got %+v", got)
	}
	for path, deny := range map[string]bool{".env": true, "a.txt": false, "..": false} {
		if got := openCodeCall(t, "pre-tool-use-read", dir, "", map[string]any{"path": path}, false); got.Deny != deny {
			t.Errorf("%s in a session without a directory: got %+v", path, got)
		}
	}
}

// macOS opens the files of its data volume under a second path that no link shows.
func TestOpenCodeKnowsASecretDirectoryByAnotherPath(t *testing.T) {
	repo, dir, home := secretRepo(t, nil)
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join("/System/Volumes/Data", real, ".ssh")
	if _, err := os.Stat(alias); err != nil {
		t.Skip("this system has no second path to its files")
	}
	for _, path := range []string{alias, filepath.Join(alias, "id_test"), filepath.Join(alias, "new"),
		filepath.Join(alias, "..", ".config", "gh", "hosts.yml"), filepath.Join(alias, "..", ".credentials", "a")} {
		for _, event := range []string{"pre-tool-use-read", "pre-tool-use-edit"} {
			if got := openCodeCall(t, event, dir, repo, map[string]any{"path": path}, false); !got.Deny {
				t.Errorf("%s of %s: got %+v", event, path, got)
			}
		}
	}
}

func TestAProjectUnderAFolderNamedSecretsCanBeWorkedOn(t *testing.T) {
	_, dir := hookRepo(t, nil)
	parent := filepath.Join(t.TempDir(), "secrets")
	repo, plain := filepath.Join(parent, "app"), filepath.Join(parent, "plain")
	writeFile(t, filepath.Join(repo, "sub", "a.txt"), "a\n")
	writeFile(t, filepath.Join(plain, "a.txt"), "a\n")
	gitIn(t, repo, "init", "-q")
	linked := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(filepath.Dir(parent), linked); err != nil {
		t.Fatal(err)
	}
	linked = filepath.Join(linked, "secrets")
	for _, c := range []struct {
		cwd, path string
		deny      bool
	}{
		{repo, "main.go", false}, {repo, "sub/a.txt", false}, {filepath.Join(repo, "sub"), "../main.go", false}, {plain, "a.txt", false},
		{repo, "secrets/a.txt", true}, {repo, "sub/secrets/a.txt", true}, {repo, "../db.txt", true}, {repo, ".env", true}, {plain, "secrets/a.txt", true},
		{repo, filepath.Join(linked, "app", "main.go"), false}, {repo, filepath.Join(linked, "app", "secrets", "a.txt"), true}, {repo, filepath.Join(linked, "db.txt"), true},
	} {
		for _, event := range []string{"pre-tool-use-read", "pre-tool-use-edit"} {
			if got := openCodeCall(t, event, dir, c.cwd, map[string]any{"path": c.path}, false); got.Deny != c.deny {
				t.Errorf("%s of %s from %s: got %+v, want deny %v", event, c.path, c.cwd, got, c.deny)
			}
		}
	}
}

func TestTheSecretFilesLevelIsTheUsers(t *testing.T) {
	for level, want := range map[string]openCodeAnswer{"notice": {Context: secretReason}, "off": {}} {
		repo, dir, _ := secretRepo(t, map[string]string{"secret-files": level})
		for _, event := range []string{"pre-tool-use-read", "pre-tool-use-edit"} {
			got := openCodeCall(t, event, dir, repo, map[string]any{"path": ".env"}, false)
			if got.Deny || strings.Contains(got.Context, "not run") || !strings.Contains(got.Context, want.Context) || (want.Context == "") != (got.Context == "") {
				t.Errorf("%s at %s: got %+v", event, level, got)
			}
		}
	}
}

func TestAnOpenCodeSearchLeavesOutSecretFiles(t *testing.T) {
	for level, want := range map[string]struct{ omits, tells bool }{"": {true, true}, "notice": {false, true}, "off": {}} {
		controls := map[string]string{}
		if level != "" {
			controls["secret-files"] = level
		}
		repo, dir, home := secretRepo(t, controls)
		secrets := []string{filepath.Join(repo, ".env"), filepath.Join(repo, "link.txt"), filepath.Join(home, ".ssh", "id_test")}
		found := append([]string{filepath.Join(repo, "a.txt"), filepath.Join(repo, ".env.example")}, secrets...)
		in := map[string]any{"sessionID": "s2", "parentID": "s1", "agent": "bushi-explorer", "callID": "c1", "cwd": repo, "configDir": dir}
		var got struct {
			Omit    []string
			Context string
		}
		in["input"] = map[string]any{"paths": found}
		if err := json.Unmarshal([]byte(hookOut(t, jsonOf(t, in), "--runtime", "opencode", "post-tool-use-search")), &got); err != nil {
			t.Fatal(err)
		}
		if want.omits != slices.Equal(got.Omit, secrets) || !want.omits && got.Omit != nil {
			t.Errorf("level %q leaves out %q", level, got.Omit)
		}
		if want.tells != strings.Contains(got.Context, secretReason+" that this search found: 3") || want.omits != strings.Contains(got.Context, "left out") || !want.tells && got.Context != "" {
			t.Errorf("level %q says %q", level, got.Context)
		}
		in["input"] = map[string]any{"paths": found[:2]}
		if out := strings.TrimSpace(hookOut(t, jsonOf(t, in), "--runtime", "opencode", "post-tool-use-search")); out != "{}" {
			t.Errorf("level %q, no secret found: %s", level, out)
		}
	}
}

// Claude Code's own permission list does this there, and it is the user's to edit.
func TestClaudeCodeLeavesSecretFilesToItsPermissions(t *testing.T) {
	repo, _, _ := secretRepo(t, map[string]string{"secret-files": "block"})
	if got := claudeCodeEdit(t, repo, filepath.Join(repo, ".env")); got != "" {
		t.Errorf("Claude Code's hook answers %q", got)
	}
}
