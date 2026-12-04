package install

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

const fixtureClaudeJSON = `{
  "numStartups": 12,
  "projects": {
    "/work/app": {"allowedTools": []}
  },
  "mcpServers": {
    "theirs": {"type": "stdio", "command": "x"}
  }
}
`

func withClaudeJSONEntry(t *testing.T, opts Options) (Options, string) {
	t.Helper()
	path := filepath.Join(opts.Adapter.ConfigDir(), ".claude.json")
	opts.Adapter = withExtra{opts.Adapter, func(dir string) []plan.Desired {
		return []plan.Desired{jsonDesired(t, "claude.mcp.docs", manifest.KindJSON, path, []string{"mcpServers", "docs"}, "", `{"type":"http","url":"https://example.test/mcp"}`)}
	}}
	return opts, path
}

func TestClaudeJSONRoundTripsByteForByte(t *testing.T) {
	t.Parallel()
	opts, path := withClaudeJSONEntry(t, setup(t))
	if err := os.WriteFile(path, []byte(fixtureClaudeJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(read(t, path)), "example.test") {
		t.Fatal("entry not written")
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); string(got) != fixtureClaudeJSON {
		t.Errorf(".claude.json not restored byte for byte:\n%s", got)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", info.Mode().Perm())
	}
}

func TestSharedJSONFileBushiCreatesIsPrivate(t *testing.T) {
	t.Parallel()
	opts, path := withClaudeJSONEntry(t, setup(t))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("created .claude.json mode = %o, want 600", info.Mode().Perm())
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".claude.json Bushi created left after uninstall: %v", err)
	}
}

func TestDanglingSymlinkIsWrittenThroughNotReplaced(t *testing.T) {
	t.Parallel()
	opts, path := withClaudeJSONEntry(t, setup(t))
	target := filepath.Join(t.TempDir(), "real-claude.json")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink replaced by a regular file: %v", err)
	}
	if !strings.Contains(string(read(t, target)), "example.test") {
		t.Error("entry not written through to the symlink target")
	}
}

func TestUninstallKeepsTheUsersDanglingSymlink(t *testing.T) {
	t.Parallel()
	opts, path := withClaudeJSONEntry(t, setup(t))
	target := filepath.Join(t.TempDir(), "real.json")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Error("uninstall deleted the user's symlink")
	}
	if _, err := os.Stat(target); err == nil {
		t.Error("the file Bushi created behind the symlink was left behind")
	}
}

func TestApplyRetriesWhenAnotherWriterChangesTheFile(t *testing.T) {
	opts, path := withClaudeJSONEntry(t, setup(t))
	if err := os.WriteFile(path, []byte(fixtureClaudeJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	beforeCompare = func(p string) {
		if p != path {
			return
		}
		if calls == 0 {
			os.WriteFile(path, []byte(strings.Replace(fixtureClaudeJSON, "12", "13", 1)), 0o600)
		}
		calls++
	}
	t.Cleanup(func() { beforeCompare = func(string) {} })
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	got := string(read(t, path))
	if !strings.Contains(got, "13") || !strings.Contains(got, "example.test") {
		t.Errorf("concurrent change or Bushi's entry lost:\n%s", got)
	}

	beforeCompare = func(p string) {
		if p == path {
			calls++
			os.WriteFile(path, []byte(strings.Replace(fixtureClaudeJSON, "12", string(rune('0'+calls%10)), 1)), 0o600)
		}
	}
	opts2, _ := withClaudeJSONEntry(t, setup(t))
	os.WriteFile(filepath.Join(opts2.Adapter.ConfigDir(), ".claude.json"), []byte(fixtureClaudeJSON), 0o600)
	path = filepath.Join(opts2.Adapter.ConfigDir(), ".claude.json")
	if err := Install(opts2); err == nil || !strings.Contains(err.Error(), "kept changing") {
		t.Errorf("err = %v, want a kept-changing error", err)
	}
}
