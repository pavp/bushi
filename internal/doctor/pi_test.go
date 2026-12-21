package doctor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents/pi"
	"github.com/pavp/bushi/internal/check"
)

func TestOnPiDoctorChecksOnlyTheEngramPartsPiHas(t *testing.T) {
	dir := t.TempDir()
	opts := Options{Adapter: pi.Adapter{Dir: dir, Version: func(context.Context) (string, error) { return pi.MinVersion, nil }}, Engram: engramWorld{mode: "full"}.deps()}
	got := findingsByID(engramFindings(opts))
	for _, id := range []string{"engram-protocol-mode", "engram-tools", "engram-duplicate"} {
		if f, ok := got[id]; ok {
			t.Errorf("doctor checks %s on Pi: %s", id, f.Text())
		}
	}
	if f := got["engram-version"]; f.Level != check.Warn || !strings.Contains(f.Message, "older than 3.8.0") {
		t.Errorf("engram 3.7.2 on Pi = %s %s, want a warning naming 3.8.0", f.Level, f.Text())
	}
	if f := got["engram-plugin"]; f.Level != check.Warn {
		t.Errorf("without the package = %s %s, want a warning", f.Level, f.Text())
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"packages":[{"source":"npm:gentle-engram@0.9.0"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if f := findingsByID(engramFindings(opts))["engram-plugin"]; f.Level != check.OK || !strings.Contains(f.Message, "0.9.0") {
		t.Errorf("with the package = %s %s, want ok with its version", f.Level, f.Text())
	}
}
