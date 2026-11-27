package manifest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pavp/bushi/internal/atomicfile"
)

const SchemaVersion = 1

var (
	ErrNewerSchema = errors.New("manifest was written by a newer bushi: upgrade bushi")
	ErrCorrupt     = errors.New("manifest is unreadable")
)

type Kind string

const (
	KindFile Kind = "file"
	KindJSON Kind = "json"
	// KindJSONElement is one member of a JSON array, found by Match instead of by position.
	KindJSONElement Kind = "json-element"
)

type Previous struct {
	Present bool            `json:"present"`
	Value   json.RawMessage `json:"value,omitempty"`
}

type Entry struct {
	ID       string   `json:"id"`
	Kind     Kind     `json:"kind"`
	File     string   `json:"file"`
	JSONPath []string `json:"jsonPath,omitempty"`
	Match    string   `json:"match,omitempty"`
	// NewContainers counts the innermost containers on JSONPath that Bushi created, so uninstall prunes only those.
	NewContainers int `json:"newContainers,omitempty"`
	// NewDirs counts the parent directories of File that Bushi created, removed again on uninstall once empty.
	NewDirs int `json:"newDirs,omitempty"`
	// NewFile marks a shared JSON file Bushi created, deleted on uninstall once nothing else remains in it.
	NewFile  bool      `json:"newFile,omitempty"`
	Hash     string    `json:"hash"`
	Previous *Previous `json:"previous,omitempty"`
}

type Manifest struct {
	Schema    int     `json:"schema"`
	Runtime   string  `json:"runtime"`
	Artifacts []Entry `json:"artifacts"`
	Pending   []Entry `json:"pending,omitempty"`
}

func New(runtime string) *Manifest {
	return &Manifest{Schema: SchemaVersion, Runtime: runtime, Artifacts: []Entry{}}
}

func Path(configDir string) string { return filepath.Join(configDir, "bushi", "manifest.json") }

// Load returns an empty manifest when none exists yet.
func Load(configDir string) (*Manifest, error) {
	data, err := os.ReadFile(Path(configDir))
	if errors.Is(err, fs.ErrNotExist) {
		return New(""), nil
	}
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	if m.Schema > SchemaVersion {
		return nil, ErrNewerSchema
	}
	return &m, nil
}

func Save(configDir string, m *Manifest) error {
	if err := os.MkdirAll(filepath.Dir(Path(configDir)), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	_, err = atomicfile.Write(Path(configDir), append(data, '\n'), 0o600)
	return err
}

// BeginIntent records the planned entries before any write, so a crash mid-apply
// leaves Bushi's own artifacts recognizable instead of looking foreign.
func (m *Manifest) BeginIntent(configDir string, planned []Entry) error {
	m.Pending = planned
	return Save(configDir, m)
}

func (m *Manifest) Finalize(configDir string, applied []Entry) error {
	m.Artifacts = applied
	m.Pending = nil
	return Save(configDir, m)
}

// Owns reports whether diskHash is the hash Bushi recorded or planned for the entry id.
func (m *Manifest) Owns(id, diskHash string) bool {
	for _, set := range [][]Entry{m.Artifacts, m.Pending} {
		for _, e := range set {
			if e.ID == id && e.Hash == diskHash {
				return true
			}
		}
	}
	return false
}

func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// HashJSON hashes the canonical form, because Claude Code rewrites these files with its own formatting.
func HashJSON(raw []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", err
	}
	canonical, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return HashBytes(canonical), nil
}
