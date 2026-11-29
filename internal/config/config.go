// Package config reads and writes the Bushi config: threshold overrides, persisted opt-outs and agent model overrides.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"

	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/content"
)

const SchemaVersion = 3

var (
	ErrNewerSchema = errors.New("config was written by a newer bushi: upgrade bushi")
	ErrInvalid     = errors.New("config is invalid")
)

// OptOutContext7 is persisted by --no-context7 so the next convergent run does not undo it.
const OptOutContext7 = "context7"

// OptOutEngram is persisted by --no-engram the same way.
const OptOutEngram = "engram"

var knownOptOuts = []string{OptOutContext7, OptOutEngram}

// Thresholds overrides built-in thresholds; a nil field keeps the value of the layer below.
type Thresholds struct {
	InvestigationCalls     *int `json:"investigationCalls,omitempty"`
	InvestigationTokensK   *int `json:"investigationTokensK,omitempty"`
	SequentialLookups      *int `json:"sequentialLookups,omitempty"`
	ExplorerHandoffTokensK *int `json:"explorerHandoffTokensK,omitempty"`
	InlineWriteFloorLines  *int `json:"inlineWriteFloorLines,omitempty"`
	SliceBudget            *int `json:"sliceBudget,omitempty"`
	ContextBackstopTokensK *int `json:"contextBackstopTokensK,omitempty"`
	TaskDocTokensK         *int `json:"taskDocTokensK,omitempty"`
	TaskLogEntries         *int `json:"taskLogEntries,omitempty"`
	TaskNotesLines         *int `json:"taskNotesLines,omitempty"`
}

// AgentOverride pins an agent's model, effort or both; an empty field inherits.
type AgentOverride struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

type Config struct {
	Schema     int                      `json:"schema"`
	Thresholds Thresholds               `json:"thresholds,omitzero"`
	OptOuts    []string                 `json:"optOuts,omitempty"`
	Agents     map[string]AgentOverride `json:"agents,omitempty"`
}

// modelID keeps a free-text ID from breaking out of its frontmatter line.
var modelID = regexp.MustCompile(`^[A-Za-z0-9._:/\[\]-]+$`)

func Path(configDir string) string { return filepath.Join(configDir, "bushi", "config.json") }

// Load returns an empty config when none exists. Anything it cannot fully understand is an
// error, so install fails before writing instead of silently dropping a mistyped setting.
func Load(configDir string) (*Config, error) {
	data, err := os.ReadFile(Path(configDir))
	if errors.Is(err, fs.ErrNotExist) {
		return &Config{Schema: SchemaVersion}, nil
	}
	if err != nil {
		return nil, err
	}
	var probe struct {
		Schema int `json:"schema"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrInvalid, Path(configDir), err)
	}
	if probe.Schema > SchemaVersion {
		return nil, fmt.Errorf("%w: %s has schema %d, this bushi reads up to %d", ErrNewerSchema, Path(configDir), probe.Schema, SchemaVersion)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrInvalid, Path(configDir), err)
	}
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrInvalid, Path(configDir), err)
	}
	return &c, nil
}

func (c *Config) validate() error {
	if c.Schema < 1 {
		return fmt.Errorf("schema must be %d", SchemaVersion)
	}
	for _, f := range c.Thresholds.fields() {
		if f.value != nil && *f.value < 1 {
			return fmt.Errorf("thresholds.%s must be at least 1, got %d", f.name, *f.value)
		}
	}
	for _, o := range c.OptOuts {
		if !slices.Contains(knownOptOuts, o) {
			return fmt.Errorf("unknown opt-out %q (known: %v)", o, knownOptOuts)
		}
	}
	for name, o := range c.Agents {
		if err := validateAgent(name, o); err != nil {
			return err
		}
	}
	return nil
}

// validateAgent checks shape only; whether the runtime knows the model is the adapter catalog's call.
func validateAgent(name string, o AgentOverride) error {
	if !slices.Contains(content.AgentNames(), name) {
		return fmt.Errorf("unknown agent %q (known: %v)", name, content.AgentNames())
	}
	if o == (AgentOverride{}) {
		return fmt.Errorf("agents.%s sets neither model nor effort", name)
	}
	if o.Model == "inherit" {
		return fmt.Errorf("agents.%s: model inherit is the default; use bushi config reset", name)
	}
	if o.Model != "" && !modelID.MatchString(o.Model) {
		return fmt.Errorf("agents.%s: model %q may hold only letters, digits and . _ : / [ ] -", name, o.Model)
	}
	if o.Effort != "" && !slices.Contains(content.EffortLevels, o.Effort) {
		return fmt.Errorf("agents.%s: unknown effort %q (known: %v)", name, o.Effort, content.EffortLevels)
	}
	return nil
}

// SetAgent replaces an agent's whole override.
func (c *Config) SetAgent(name string, o AgentOverride) error {
	if err := validateAgent(name, o); err != nil {
		return err
	}
	if c.Agents == nil {
		c.Agents = map[string]AgentOverride{}
	}
	c.Agents[name] = o
	return nil
}

// Describe states the override in words, as config set and doctor print it.
func (o AgentOverride) Describe() string {
	switch {
	case o.Model == "" && o.Effort == "":
		return "inherits the session model and effort"
	case o.Model == "":
		return "session model, effort " + o.Effort
	case o.Effort == "":
		return "model " + o.Model + ", no effort setting"
	}
	return "model " + o.Model + ", effort " + o.Effort
}

// ResetAgent removes an agent's override so it inherits again.
func (c *Config) ResetAgent(name string) error {
	if !slices.Contains(content.AgentNames(), name) {
		return fmt.Errorf("unknown agent %q (known: %v)", name, content.AgentNames())
	}
	delete(c.Agents, name)
	return nil
}

type field struct {
	name  string
	value *int
	base  *int
}

func (t *Thresholds) fields() []field {
	return t.against(&content.Thresholds{})
}

func (t *Thresholds) against(b *content.Thresholds) []field {
	return []field{
		{"investigationCalls", t.InvestigationCalls, &b.InvestigationCalls},
		{"investigationTokensK", t.InvestigationTokensK, &b.InvestigationTokensK},
		{"sequentialLookups", t.SequentialLookups, &b.SequentialLookups},
		{"explorerHandoffTokensK", t.ExplorerHandoffTokensK, &b.ExplorerHandoffTokensK},
		{"inlineWriteFloorLines", t.InlineWriteFloorLines, &b.InlineWriteFloorLines},
		{"sliceBudget", t.SliceBudget, &b.SliceBudget},
		{"contextBackstopTokensK", t.ContextBackstopTokensK, &b.ContextBackstopTokensK},
		{"taskDocTokensK", t.TaskDocTokensK, &b.TaskDocTokensK},
		{"taskLogEntries", t.TaskLogEntries, &b.TaskLogEntries},
		{"taskNotesLines", t.TaskNotesLines, &b.TaskNotesLines},
	}
}

// Resolve applies precedence: task frontmatter, then config, then the built-in default.
// frontmatter may be nil until task documents carry thresholds.
func (c *Config) Resolve(frontmatter *Thresholds) content.Thresholds {
	out := content.DefaultThresholds
	for _, layer := range []*Thresholds{&c.Thresholds, frontmatter} {
		if layer == nil {
			continue
		}
		for _, f := range layer.against(&out) {
			if f.value != nil {
				*f.base = *f.value
			}
		}
	}
	return out
}

func (c *Config) OptedOut(name string) bool { return slices.Contains(c.OptOuts, name) }

func (c *Config) SetOptOut(name string, on bool) error {
	if !slices.Contains(knownOptOuts, name) {
		return fmt.Errorf("unknown opt-out %q", name)
	}
	c.OptOuts = slices.DeleteFunc(c.OptOuts, func(o string) bool { return o == name })
	if on {
		c.OptOuts = append(c.OptOuts, name)
		sort.Strings(c.OptOuts)
	}
	return nil
}

func (c *Config) isDefault() bool {
	for _, f := range c.Thresholds.fields() {
		if f.value != nil {
			return false
		}
	}
	return len(c.OptOuts) == 0 && len(c.Agents) == 0
}

// Save writes the config, but never creates the file just to hold defaults.
func Save(configDir string, c *Config) error {
	c.Schema = SchemaVersion
	if err := c.validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if c.isDefault() {
		if _, err := os.Stat(Path(configDir)); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(Path(configDir)), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	_, err = atomicfile.Write(Path(configDir), append(data, '\n'), 0o600)
	return err
}
