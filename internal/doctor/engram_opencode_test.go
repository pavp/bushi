package doctor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents/opencode"
	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/engram"
)

func TestEngramFindingsOnOpenCodeAskOnlyForWhatItUses(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "plugins", "engram.ts")
	opts := engramOpts(dir, engramWorld{mode: "full", missing: map[string]bool{"jq": true, "curl": true}})
	opts.Adapter = opencode.Adapter{Dir: dir}
	ids := func() (out []string) {
		for _, f := range engramFindings(opts) {
			out = append(out, f.ID)
		}
		return out
	}
	opts.Engram.Server = &engram.Server{URL: "http://127.0.0.1:1"}
	if f := findingsByID(engramFindings(opts))["engram-server"]; !strings.HasSuffix(f.Message, "the next OpenCode session starts one") {
		t.Errorf("engram-server = %+v", f)
	}
	opts.Engram.Server = nil
	if got := ids(); !slices.Equal(got, []string{"engram-version", "engram-plugin"}) {
		t.Errorf("findings = %v", got)
	}
	if f := findingsByID(engramFindings(opts))["engram-plugin"]; f.Level != check.Warn || !strings.Contains(f.Message, "not installed in "+dir) || f.Remedy != "run bushi install --runtime opencode" {
		t.Errorf("without the plugin: %+v", f)
	}
	gone := opts
	gone.Engram = engramWorld{missing: map[string]bool{"engram": true}}.deps()
	if f := findingsByID(engramFindings(gone))["engram-version"]; !strings.HasPrefix(f.Remedy, "run bushi install --runtime opencode again") {
		t.Errorf("without engram: %+v", f)
	}
	os.MkdirAll(filepath.Dir(target), 0o755)
	if err := os.WriteFile(target, []byte("plugin"), 0o644); err != nil {
		t.Fatal(err)
	}
	if f := findingsByID(engramFindings(opts))["engram-plugin"]; f.Level != check.OK || f.Message != "Engram's plugin is "+target {
		t.Errorf("with the plugin: %+v", f)
	}
}
