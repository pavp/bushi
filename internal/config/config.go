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
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/content"
)

const SchemaVersion = 11

var (
	ErrNewerSchema = errors.New("config was written by a newer bushi: upgrade bushi")
	ErrInvalid     = errors.New("config is invalid")
)

// OptOutContext7 is persisted by --no-context7 so the next convergent run does not undo it.
const OptOutContext7 = "context7"

// OptOutEngram is persisted by --no-engram the same way.
const OptOutEngram = "engram"

// OptOutPlanGate is persisted by --no-plan-gate the same way; the hooks that share the plan gate read it too.
const OptOutPlanGate = "plan-gate"

// OptOutWorktreeFiles is persisted by --no-worktree-files the same way; only the hooks that copy the files read it.
const OptOutWorktreeFiles = "worktree-files"

var knownOptOuts = []string{OptOutContext7, OptOutEngram, OptOutPlanGate, OptOutWorktreeFiles}

// ControlLevels are what a hook control does when its rule matches: refuse the call, let it run with a notice, or nothing.
var ControlLevels = []string{"block", "notice", "off"}

// ControlRules are the rule ids a level can be set for, as the hooks log them.
var ControlRules = []string{
	"bushi-state", "commit-conflict-markers", "commit-default-branch", "commit-default-branch-risk", "commit-identity",
	"commit-risk-trailer", "commit-secrets", "commit-slice-budget", "commit-staged-first", "commit-subject",
	"commit-test-weakened", "commit-tests-unstaged", "destructive-command", "git-clean-bushi", "git-discard-uncommitted", "launch-contradiction",
	"launch-prompt", "launch-stale-document", "launch-surfaces", "merge-unverified", "plan-changed", "plan-gate", "push-scope",
	"secret-files", "stop-risk-line", "stop-substack", "stop-verifier-bound", "task-document-invalid", "verifier-recheck-limit", "writer-surfaces",
}

// retiredRules are ids of rules Bushi no longer has: a config that sets one stays valid, without effect.
var retiredRules = []string{"publish-unverified", "push-delete-branch"}

// PermissionModes are the values Claude Code takes for permissions.defaultMode; its manual alias for
// default is left out because Claude Code before 2.1.200 does not know it.
var PermissionModes = []string{"default", "acceptEdits", "plan", "auto", "dontAsk", "bypassPermissions"}

// Thresholds overrides built-in thresholds; a nil field keeps the value of the layer below.
type Thresholds struct {
	InvestigationCalls     *int `json:"investigationCalls,omitempty"`
	InvestigationTokensK   *int `json:"investigationTokensK,omitempty"`
	SequentialLookups      *int `json:"sequentialLookups,omitempty"`
	ExplorerHandoffTokensK *int `json:"explorerHandoffTokensK,omitempty"`
	ExplorerMaxTurns       *int `json:"explorerMaxTurns,omitempty"`
	InlineWriteFloorLines  *int `json:"inlineWriteFloorLines,omitempty"`
	ReviewTextLines        *int `json:"reviewTextLines,omitempty"`
	SliceBudget            *int `json:"sliceBudget,omitempty"`
	ContextBackstopTokensK *int `json:"contextBackstopTokensK,omitempty"`
	TaskDocTokensK         *int `json:"taskDocTokensK,omitempty"`
	TaskLogEntries         *int `json:"taskLogEntries,omitempty"`
	TaskNotesLines         *int `json:"taskNotesLines,omitempty"`
	// AutoCompactWindowTokensK is the window the zones assume when Claude Code's settings name none.
	AutoCompactWindowTokensK *int `json:"autoCompactWindowTokensK,omitempty"`
}

// DefaultAutoCompactWindowK is the window assumed when neither the settings nor Claude Code's cache name one:
// where Claude Code compacted a native 1M window before 2.1.334 (model-config docs).
const DefaultAutoCompactWindowK = 967

// BuiltinAgents are the runtimes' own agents an override may name, Claude Code's and OpenCode's; each adapter
// refuses the other's. Bushi renders no agent file for them: Claude Code's gets its override when it is
// launched, OpenCode's from Bushi's plugin.
var BuiltinAgents = []string{"general-purpose", "general"}

// OverridableAgents lists Bushi's agents, then the built-in ones.
func OverridableAgents() []string {
	return append(slices.Clone(content.AgentNames()), BuiltinAgents...)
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
	// PermissionMode is the mode --permission-mode chose; later installs write it instead of the default.
	PermissionMode string `json:"permissionMode,omitempty"`
	// Controls sets the level of a hook control by its rule id; one left out keeps its default.
	Controls map[string]string `json:"controls,omitempty"`
	// ownEfforts accepts effort levels outside EffortLevels on a provider/model.
	ownEfforts bool
}

// modelID keeps a free-text ID from breaking out of its frontmatter line, where a leading ~ or @ is no plain text.
var modelID = regexp.MustCompile(`^[A-Za-z0-9._:/\[\]-][A-Za-z0-9._:/\[\]@~-]*$`)

// effortID is the shape of a level outside EffortLevels, which a runtime whose models name their own efforts accepts.
var effortID = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func Path(configDir string) string { return filepath.Join(configDir, "bushi", "config.json") }

// Load returns an empty config when none exists. Anything it cannot fully understand is an
// error, so install fails before writing instead of silently dropping a mistyped setting.
func Load(configDir string) (*Config, error) { return LoadFor(configDir, false) }

// LoadFor is Load for a runtime; ownEfforts is its content.Features.OwnEfforts, and what is saved later keeps it.
func LoadFor(configDir string, ownEfforts bool) (*Config, error) {
	data, err := os.ReadFile(Path(configDir))
	if errors.Is(err, fs.ErrNotExist) {
		return &Config{Schema: SchemaVersion, ownEfforts: ownEfforts}, nil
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
	c := Config{ownEfforts: ownEfforts}
	if err := dec.Decode(&c); err != nil {
		if strings.HasPrefix(err.Error(), "json: unknown field") {
			return nil, fmt.Errorf("%w: %s: %v (a typo, or a key from a newer bushi: then upgrade bushi)", ErrInvalid, Path(configDir), err)
		}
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
	if key, need := c.newestKey(); need > c.Schema {
		return fmt.Errorf("%s needs schema %d or later, but the file declares schema %d; set \"schema\": %d, so an older bushi says \"upgrade bushi\" instead of rejecting the key", key, need, c.Schema, SchemaVersion)
	}
	for _, f := range c.Thresholds.fields() {
		if f.value != nil && *f.value < 1 {
			return fmt.Errorf("thresholds.%s must be at least 1, got %d", f.name, *f.value)
		}
	}
	if w := c.Thresholds.AutoCompactWindowTokensK; w != nil && *w < 100 {
		return fmt.Errorf("thresholds.autoCompactWindowTokensK must be at least 100 (Claude Code's minimum window), got %d", *w)
	}
	if w := c.Thresholds.AutoCompactWindowTokensK; w != nil && *w > 1000 {
		return fmt.Errorf("thresholds.autoCompactWindowTokensK must be at most 1000 (Claude Code's maximum window), got %d", *w)
	}
	for _, o := range c.OptOuts {
		if !slices.Contains(knownOptOuts, o) {
			return fmt.Errorf("unknown opt-out %q (known: %v)", o, knownOptOuts)
		}
	}
	for name, o := range c.Agents {
		if err := c.validateAgent(name, o); err != nil {
			return err
		}
	}
	for name, level := range c.Controls {
		if !slices.Contains(ControlRules, name) && !slices.Contains(retiredRules, name) {
			return fmt.Errorf("unknown control %q (known: %s)", name, strings.Join(ControlRules, ", "))
		}
		if !slices.Contains(ControlLevels, level) {
			return fmt.Errorf("controls.%s: level %q is not one of %s", name, level, strings.Join(ControlLevels, ", "))
		}
	}
	if c.PermissionMode != "" && !slices.Contains(PermissionModes, c.PermissionMode) {
		return fmt.Errorf("permissionMode %q is not one of %s", c.PermissionMode, strings.Join(PermissionModes, ", "))
	}
	return nil
}

// newestKey returns the set key that arrived with the highest schema, and that schema. An older
// binary trusts the declared schema, so a key newer than it reaches that binary as an unknown key.
func (c *Config) newestKey() (string, int) {
	key, need := "", 1
	for _, k := range []struct {
		name   string
		set    bool
		schema int
	}{
		{"thresholds.taskDocTokensK", c.Thresholds.TaskDocTokensK != nil, 2},
		{"thresholds.taskLogEntries", c.Thresholds.TaskLogEntries != nil, 2},
		{"thresholds.taskNotesLines", c.Thresholds.TaskNotesLines != nil, 2},
		{"agents", len(c.Agents) > 0, 3},
		{"thresholds.autoCompactWindowTokensK", c.Thresholds.AutoCompactWindowTokensK != nil, 4},
		{"permissionMode", c.PermissionMode != "", 5},
		{"thresholds.explorerMaxTurns", c.Thresholds.ExplorerMaxTurns != nil, 6},
		{"agents.general-purpose", c.Agents["general-purpose"] != (AgentOverride{}), 7},
		{"controls", len(c.Controls) > 0, 8},
		{"thresholds.reviewTextLines", c.Thresholds.ReviewTextLines != nil, 10},
		{"agents.general", c.Agents["general"] != (AgentOverride{}), 11},
		{"agents.bushi-reviewer", c.Agents["bushi-reviewer"] != (AgentOverride{}), 9},
	} {
		if k.set && k.schema > need {
			key, need = k.name, k.schema
		}
	}
	return key, need
}

// validateAgent checks shape only; whether the runtime knows the model is the adapter catalog's call.
func (c *Config) validateAgent(name string, o AgentOverride) error {
	if !slices.Contains(OverridableAgents(), name) {
		return fmt.Errorf("unknown agent %q (known: %v)", name, OverridableAgents())
	}
	if o == (AgentOverride{}) {
		return fmt.Errorf("agents.%s sets neither model nor effort", name)
	}
	if o.Model == "inherit" {
		return fmt.Errorf("agents.%s: model inherit is the default; use bushi config reset", name)
	}
	if o.Model != "" && !modelID.MatchString(o.Model) {
		return fmt.Errorf("agents.%s: model %q may hold only letters, digits and . _ : / [ ] @ ~ -, and not start with @ or ~", name, o.Model)
	}
	if o.Effort != "" && !slices.Contains(content.EffortLevels, o.Effort) && !(c.ownEfforts && strings.Contains(o.Model, "/") && effortID.MatchString(o.Effort)) {
		return fmt.Errorf("agents.%s: unknown effort %q (known: %v)", name, o.Effort, content.EffortLevels)
	}
	return nil
}

// SetAgent replaces an agent's whole override.
func (c *Config) SetAgent(name string, o AgentOverride) error {
	if err := c.validateAgent(name, o); err != nil {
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
	if !slices.Contains(OverridableAgents(), name) {
		return fmt.Errorf("unknown agent %q (known: %v)", name, OverridableAgents())
	}
	delete(c.Agents, name)
	return nil
}

type field struct {
	name  string
	value *int
	base  *int
}

// fields adds the keys that only hooks read to the rendered ones Resolve layers.
func (t *Thresholds) fields() []field {
	return append(t.against(&content.Thresholds{}), field{"autoCompactWindowTokensK", t.AutoCompactWindowTokensK, new(int)})
}

func (t *Thresholds) against(b *content.Thresholds) []field {
	return []field{
		{"investigationCalls", t.InvestigationCalls, &b.InvestigationCalls},
		{"investigationTokensK", t.InvestigationTokensK, &b.InvestigationTokensK},
		{"sequentialLookups", t.SequentialLookups, &b.SequentialLookups},
		{"explorerHandoffTokensK", t.ExplorerHandoffTokensK, &b.ExplorerHandoffTokensK},
		{"explorerMaxTurns", t.ExplorerMaxTurns, &b.ExplorerMaxTurns},
		{"inlineWriteFloorLines", t.InlineWriteFloorLines, &b.InlineWriteFloorLines},
		{"reviewTextLines", t.ReviewTextLines, &b.ReviewTextLines},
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

// AutoCompactWindowTokens is the configured window fallback, else DefaultAutoCompactWindowK.
func (c *Config) AutoCompactWindowTokens() int {
	if w := c.Thresholds.AutoCompactWindowTokensK; w != nil {
		return *w * 1000
	}
	return DefaultAutoCompactWindowK * 1000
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
	return len(c.OptOuts) == 0 && len(c.Agents) == 0 && c.PermissionMode == "" && len(c.Controls) == 0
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
