package doctor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents/opencode"
	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/content"
)

// memoryOnOpenCode is the OpenCode adapter with Engram on.
type memoryOnOpenCode struct{ opencode.Adapter }

func (m memoryOnOpenCode) Features() content.Features {
	f := m.Adapter.Features()
	f.NoMemory = false
	return f
}

func TestEngramFindingsOnOpenCodeAskOnlyForWhatItUses(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "plugins", "engram.ts")
	opts := engramOpts(dir, engramWorld{mode: "full", missing: map[string]bool{"jq": true, "curl": true}})
	opts.Adapter = memoryOnOpenCode{opencode.Adapter{Dir: dir}}
	ids := func() (out []string) {
		for _, f := range engramFindings(opts) {
			out = append(out, f.ID)
		}
		return out
	}
	if got := ids(); !slices.Equal(got, []string{"engram-version", "engram-plugin"}) {
		t.Errorf("findings = %v", got)
	}
	if f := findingsByID(engramFindings(opts))["engram-plugin"]; f.Level != check.Warn || !strings.Contains(f.Message, "not installed in "+dir) || f.Remedy != "run bushi install --runtime opencode" {
		t.Errorf("without the plugin: %+v", f)
	}
	os.MkdirAll(filepath.Dir(target), 0o755)
	if err := os.WriteFile(target, []byte("plugin"), 0o644); err != nil {
		t.Fatal(err)
	}
	if f := findingsByID(engramFindings(opts))["engram-plugin"]; f.Level != check.OK || f.Message != "Engram's plugin is "+target {
		t.Errorf("with the plugin: %+v", f)
	}
}
