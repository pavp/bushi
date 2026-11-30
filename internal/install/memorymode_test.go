package install

import (
	"testing"

	"github.com/pavp/bushi/internal/config"
)

func TestMemoryModeIsPersistedAndKeptByLaterRuns(t *testing.T) {
	opts := setup(t)
	opts.MemoryMode = "hybrid"
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.MemoryMode = ""
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(opts.Adapter.ConfigDir())
	if err != nil || cfg.MemoryMode != "hybrid" {
		t.Fatalf("memory mode = %q, err %v; want hybrid kept", cfg.MemoryMode, err)
	}
	opts.MemoryMode = "model"
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := config.Load(opts.Adapter.ConfigDir()); cfg.MemoryMode != "model" {
		t.Errorf("memory mode = %q after switching, want model", cfg.MemoryMode)
	}
}
