package globalrecord

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplacedEngramHashChangesOnlyForABinaryBushiOwns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engram")
	os.WriteFile(path, []byte("x"), 0o755)
	cases := []struct {
		name   string
		binary *EngramBinary
		want   bool
	}{
		{"owned download", &EngramBinary{Method: MethodDownload, Path: path, Hash: "old"}, true},
		{"brew", &EngramBinary{Method: MethodBrew, Formula: "f"}, false},
		{"another path", &EngramBinary{Method: MethodDownload, Path: filepath.Join(t.TempDir(), "engram"), Hash: "old"}, false},
		{"not installed by Bushi", nil, false},
	}
	for _, c := range cases {
		r := New()
		r.Engram.Binary = c.binary
		got := r.SetReplacedEngramHash(path, "new")
		if got != c.want {
			t.Errorf("%s: SetReplacedEngramHash = %v, want %v", c.name, got, c.want)
		}
		if c.want && r.Engram.Binary.Hash != "new" {
			t.Errorf("%s: hash = %q", c.name, r.Engram.Binary.Hash)
		}
		if !c.want && c.binary != nil && c.binary.Hash == "new" {
			t.Errorf("%s: hash changed for a binary Bushi does not own", c.name)
		}
		if c.binary == nil && r.Engram.Binary != nil {
			t.Errorf("%s: ownership was created", c.name)
		}
	}
}
