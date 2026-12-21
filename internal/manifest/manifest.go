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
	"slices"

	"github.com/pavp/bushi/internal/atomicfile"
)

// SchemaVersion 3 adds the Engram state; schema 2 (digest, seeds, policy outcomes) and 1 still load.
const SchemaVersion = 3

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

// OutcomeSeedRemoved marks a seed the user removed: Bushi no longer owns it and never adds it again,
// even when the user later adds an identical value.
const OutcomeSeedRemoved = "seed-removed"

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
	// Seeded marks a one-time seed: once the user removes it, Bushi never adds it again.
	Seeded bool `json:"seeded,omitempty"`
	// Outcome is the policy decision taken at plan time, stored instead of the predicate that produced it.
	Outcome string `json:"outcome,omitempty"`
}

// Engram is this config directory's Engram state: plugin ownership lives here because plugins live under the directory.
type Engram struct {
	PluginOwned bool `json:"pluginOwned,omitempty"`
	// SetupVersion is the engram version the last successful engram setup ran with.
	SetupVersion string `json:"setupVersion,omitempty"`
	// Keys are the settings entries engram setup added (absent before it ran), removed on uninstall while unchanged.
	Keys []Entry `json:"keys,omitempty"`
	// MCP is the server entry setup registered, removed through the runtime's own command.
	MCP *Entry `json:"mcp,omitempty"`
	// CreatedFiles are the files engram setup created (absent before it ran), removed on uninstall once they hold no data.
	CreatedFiles []string `json:"createdFiles,omitempty"`
}

// Companion is a third-party package an adapter describes for core to install with the runtime's own command.
type Companion struct {
	ID string
	// Provides is what the user goes without while the package is missing.
	Provides string
	Install  []string
	// Update brings the installed package to its latest version.
	Update  []string
	Remove  []string
	Present bool
	// AsInstalled means the entry is still the one Install writes; any other form is the user's own.
	AsInstalled bool
}

type Manifest struct {
	Schema    int     `json:"schema"`
	Runtime   string  `json:"runtime"`
	Digest    string  `json:"digest,omitempty"`
	Artifacts []Entry `json:"artifacts"`
	Pending   []Entry `json:"pending,omitempty"`
	Engram    *Engram `json:"engram,omitempty"`
	// Companions are the ids of the companion packages Bushi installed; one the user already had is not listed.
	Companions []string `json:"companions,omitempty"`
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
	m.Schema = SchemaVersion
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	_, err = atomicfile.Write(Path(configDir), append(data, '\n'), 0o600)
	return err
}

// Recorded returns what Bushi knows about id given the disk hash: a pending entry when the disk
// proves its write landed, else the finalized entry. A pending write that never landed is not Bushi's.
func (m *Manifest) Recorded(id, diskHash string) *Entry {
	for i := range m.Pending {
		if p := &m.Pending[i]; p.ID == id && p.Hash == diskHash {
			return p
		}
	}
	for i := range m.Artifacts {
		if a := &m.Artifacts[i]; a.ID == id {
			return a
		}
	}
	return nil
}

// Known lists finalized entries, then pending ones a crashed run planned without finalizing.
func (m *Manifest) Known() []Entry {
	out := append([]Entry{}, m.Artifacts...)
	for _, p := range m.Pending {
		if !slices.ContainsFunc(m.Artifacts, func(a Entry) bool { return a.ID == p.ID }) {
			out = append(out, p)
		}
	}
	return out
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
			if e.ID == id && e.Hash == diskHash && e.Outcome != OutcomeSeedRemoved {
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
