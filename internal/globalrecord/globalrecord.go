// Package globalrecord keeps the user-level record of every Bushi install and the Engram state
// Bushi owns across them, outside any one config directory.
package globalrecord

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/pavp/bushi/internal/atomicfile"
)

const SchemaVersion = 1

// HomeEnv overrides the record directory (default ~/.bushi); it must be absolute.
const HomeEnv = "BUSHI_HOME"

var (
	ErrNewerSchema = errors.New("global record was written by a newer bushi: upgrade bushi")
	ErrCorrupt     = errors.New("global record is unreadable")
)

type Method string

const (
	MethodBrew     Method = "brew"
	MethodDownload Method = "download"
)

type Install struct {
	ConfigDir string `json:"configDir"`
	Runtime   string `json:"runtime"`
}

// EngramBinary is present only when Bushi installed the engram binary itself.
type EngramBinary struct {
	Method  Method `json:"method"`
	Formula string `json:"formula,omitempty"`
	Path    string `json:"path,omitempty"`
	Hash    string `json:"hash,omitempty"`
}

type Engram struct {
	// PreviousProtocolMode holds, per agent slug, the mode found before Bushi set it to slim.
	PreviousProtocolMode map[string]string `json:"previousProtocolMode,omitempty"`
	Binary               *EngramBinary     `json:"binary,omitempty"`
}

type Record struct {
	Schema   int       `json:"schema"`
	Installs []Install `json:"installs"`
	Engram   Engram    `json:"engram"`
}

func New() *Record { return &Record{Schema: SchemaVersion, Installs: []Install{}} }

func Dir(getenv func(string) string, home string) (string, error) {
	if v := getenv(HomeEnv); v != "" {
		if !filepath.IsAbs(v) {
			return "", fmt.Errorf("%s must be an absolute path, got %q", HomeEnv, v)
		}
		return filepath.Clean(v), nil
	}
	if home == "" {
		return "", errors.New("cannot locate the home directory for the global record")
	}
	return filepath.Join(home, ".bushi"), nil
}

func Path(dir string) string { return filepath.Join(dir, "installs.json") }

// Load returns an empty record when none exists yet.
func Load(dir string) (*Record, error) {
	data, err := os.ReadFile(Path(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return New(), nil
	}
	if err != nil {
		return nil, err
	}
	r := New()
	if err := json.Unmarshal(data, r); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrCorrupt, Path(dir), err)
	}
	if r.Schema > SchemaVersion {
		return nil, fmt.Errorf("%w: %s has schema %d, this bushi reads up to %d", ErrNewerSchema, Path(dir), r.Schema, SchemaVersion)
	}
	if r.Installs == nil {
		r.Installs = []Install{}
	}
	return r, nil
}

func Save(dir string, r *Record) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	r.Schema = SchemaVersion
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	_, err = atomicfile.Write(Path(dir), append(data, '\n'), 0o600)
	return err
}

// canonical resolves symlinks once the directory exists, so the path a first install recorded before
// creating the directory and the resolved path a later run sees name the same install.
func canonical(dir string) string {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return filepath.Clean(dir)
}

// SameDir reports whether two paths name the same config directory once symlinks are resolved.
func SameDir(a, b string) bool { return canonical(a) == canonical(b) }

func (r *Record) index(configDir string) int {
	want := canonical(configDir)
	return slices.IndexFunc(r.Installs, func(i Install) bool { return canonical(i.ConfigDir) == want })
}

func (r *Record) Has(configDir string) bool { return r.index(configDir) >= 0 }

// Add records an install and reports whether the record changed.
func (r *Record) Add(configDir, runtime string) bool {
	dir := canonical(configDir)
	if i := r.index(configDir); i >= 0 {
		if r.Installs[i] == (Install{ConfigDir: dir, Runtime: runtime}) {
			return false
		}
		r.Installs[i] = Install{ConfigDir: dir, Runtime: runtime}
		return true
	}
	r.Installs = append(r.Installs, Install{ConfigDir: dir, Runtime: runtime})
	return true
}

// Prune drops installs whose manifest no longer exists and returns them, in record order.
func (r *Record) Prune(manifestExists func(configDir string) bool) []Install {
	var dropped []Install
	r.Installs = slices.DeleteFunc(r.Installs, func(i Install) bool {
		if manifestExists(i.ConfigDir) {
			return false
		}
		dropped = append(dropped, i)
		return true
	})
	return dropped
}

// Remove drops an install and reports whether the record changed.
func (r *Record) Remove(configDir string) bool {
	i := r.index(configDir)
	if i < 0 {
		return false
	}
	r.Installs = slices.Delete(r.Installs, i, i+1)
	return true
}

// SetReplacedEngramHash records the hash of an engram that bushi upgrade replaced at path, only when
// Bushi downloaded that binary; upgrading never creates ownership.
func (r *Record) SetReplacedEngramHash(path, hash string) bool {
	b := r.Engram.Binary
	if b == nil || b.Method != MethodDownload {
		return false
	}
	owned, err1 := os.Stat(b.Path)
	replaced, err2 := os.Stat(path)
	if err1 != nil || err2 != nil || !os.SameFile(owned, replaced) {
		return false
	}
	b.Hash = hash
	return true
}
