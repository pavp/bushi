package install

import (
	"testing"

	"github.com/pavp/bushi/internal/config"
)

func TestNoWorktreeFilesIsKeptByLaterInstalls(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	optedOut := opts
	optedOut.NoWorktreeFiles = true
	for _, step := range []struct {
		opts Options
		want bool
	}{{opts, false}, {optedOut, true}, {opts, true}} {
		if err := Install(step.opts); err != nil {
			t.Fatal(err)
		}
		if cfg, err := config.Load(opts.Adapter.ConfigDir()); err != nil || cfg.OptedOut(config.OptOutWorktreeFiles) != step.want {
			t.Errorf("NoWorktreeFiles %v: %v, want opted out %v", step.opts.NoWorktreeFiles, err, step.want)
		}
	}
}
