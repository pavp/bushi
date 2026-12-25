// Package opencode is the OpenCode v2 adapter: it describes Bushi in OpenCode's formats and locations.
package opencode

import (
	"context"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

const (
	// RuntimeID names OpenCode in install records and on the command line.
	RuntimeID = "opencode"
	// RenderVersion changes whenever Render's output changes for the same desired state, so installs see the skew.
	RenderVersion = 4
)

// Adapter describes Bushi for OpenCode; core plans, writes and records.
type Adapter struct {
	// Dir is the resolved OpenCode config directory, which also keys the install.
	Dir string
	// Version reads what the installed opencode prints for --version.
	Version func(context.Context) (string, error)
	// Catalog reads the models OpenCode offers; it runs OpenCode, so whoever builds the adapter caches it.
	Catalog func() ([]content.Model, error)
}

// What an install or its result tells the user about Bushi on OpenCode.
const (
	RestartNote      = "Restart OpenCode: a running one does not load Bushi until then."
	ExperimentalNote = "Bushi on OpenCode is experimental: the verifier check before publishing and Engram memory do not run there yet."
)

// Host is what the hook handlers need to know of OpenCode.
var Host = agents.Host{
	OwnEfforts:       true,
	TaskRulesInText:  true,
	NoMemory:         true,
	Product:          "OpenCode",
	Install:          "bushi install --runtime " + RuntimeID,
	BackgroundOption: "background",
	NoVerifier:       "Bushi cannot record a bushi-verifier's verdict on OpenCode yet, so ask the user before publishing",
	Unserved:         []string{"publish-unverified", "merge-unverified"},
	RenderVersion:    RenderVersion,
}

var vocabulary = content.Vocabulary{
	Product:      "OpenCode",
	Agent:        "subagent",
	Skill:        "skill",
	Shell:        "shell",
	Ask:          "question",
	FileEdit:     "edit, write, patch",
	GeneralAgent: "general",
}

func (a Adapter) RuntimeID() string  { return RuntimeID }
func (a Adapter) ConfigDir() string  { return a.Dir }
func (a Adapter) RenderVersion() int { return RenderVersion }

func (a Adapter) InstallCommand() string { return Host.Install }

// Features leaves Engram out: its plugin is not proven on OpenCode v2. The task document rules stay in the text,
// since no hook could send them again after a compaction.
func (a Adapter) Features() content.Features {
	return content.Features{NoMemory: true, OwnEfforts: true, TaskRulesInText: true, Vocabulary: vocabulary}
}

// PermissionMode is zero: OpenCode allows every tool by default and has no permission mode setting.
func (a Adapter) PermissionMode(string) (plan.Desired, error) { return plan.Desired{}, nil }

func (a Adapter) EngramSetup(string) []string                    { return nil }
func (a Adapter) EngramPlugin() (string, bool)                   { return "", false }
func (a Adapter) EngramPluginUninstall() []string                { return nil }
func (a Adapter) EngramSetupKeys() []manifest.Entry              { return nil }
func (a Adapter) EngramPluginSetting() string                    { return "" }
func (a Adapter) EngramSetupFiles() []string                     { return nil }
func (a Adapter) EngramAllowRules() (string, []string, []string) { return "", nil, nil }
func (a Adapter) EngramMCP() (manifest.Entry, []string)          { return manifest.Entry{}, nil }
func (a Adapter) EngramPluginShipsMCP() bool                     { return false }
