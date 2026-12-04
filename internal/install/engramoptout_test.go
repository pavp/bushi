package install

import (
	"os"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/config"
)

func TestNoEngramPersistsTheOptOutAndDropsTheMemoryRules(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	style := opts.Adapter.ConfigDir() + "/output-styles/bushi.md"
	if data, _ := os.ReadFile(style); !strings.Contains(string(data), "### Memory") {
		t.Fatal("default install lacks the memory rules")
	}
	opts.NoEngram = true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(opts.Adapter.ConfigDir())
	if err != nil || !cfg.OptedOut(config.OptOutEngram) {
		t.Fatalf("opt-out not persisted: %v", err)
	}
	opts.NoEngram = false
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(style); strings.Contains(string(data), "### Memory") {
		t.Error("a later run without the flag brought the memory rules back")
	}
}
