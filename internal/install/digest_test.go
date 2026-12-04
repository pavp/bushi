package install

import (
	"testing"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
)

func TestInstallRecordsTheDesiredStateDigest(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	want, err := content.Digest(claude.RenderVersion)
	if err != nil {
		t.Fatal(err)
	}
	if m.Digest == "" || m.Digest != want {
		t.Errorf("manifest digest = %q, want %q", m.Digest, want)
	}
}
