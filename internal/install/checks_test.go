package install

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents/claude"
)

func TestInstallWarnsAndProceeds(t *testing.T) {
	t.Parallel()
	for _, dry := range []bool{false, true} {
		opts := setup(t)
		a := opts.Adapter.(claude.Adapter)
		a.Version = func(context.Context) (string, error) { return "2.0.1 (Claude Code)", nil }
		opts.Adapter = a
		os.WriteFile(filepath.Join(a.Root.Dir, "CLAUDE.md"), []byte("Always use tabs."), 0o644)
		out := &bytes.Buffer{}
		opts.Out, opts.DryRun = out, dry
		if err := Install(opts); err != nil {
			t.Fatalf("dry-run %v: Install failed on a warning: %v", dry, err)
		}
		for _, want := range []string{"warning: Claude Code 2.0.1 is older than", "warning: " + filepath.Join(a.Root.Dir, "CLAUDE.md")} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("dry-run %v: output lacks %q:\n%s", dry, want, out)
			}
		}
		if _, err := os.Stat(filepath.Join(a.Root.Dir, "output-styles", "bushi.md")); (err == nil) == dry {
			t.Errorf("dry-run %v: output style presence wrong: %v", dry, err)
		}
	}
}
