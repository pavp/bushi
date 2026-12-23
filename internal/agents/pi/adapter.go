package pi

import (
	"context"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

// RuntimeID names the Pi coding agent in install records and on the command line.
const RuntimeID = "pi"

// PackageSource is the packages entry Bushi adds to settings.json, in the form pi install writes: the
// package directory relative to the settings file.
const PackageSource = "bushi/package"

// RenderVersion versions what this adapter renders, as claude.RenderVersion does for Claude Code.
const RenderVersion = 2

// MinVersion is the oldest Pi release Bushi was tested on; install refuses an older one.
const MinVersion = "1.10.0"

// InstallCommand is Pi's official installer, which pins Pi's dependencies.
const InstallCommand = "curl -fsSL https://pi.dev/install.sh | sh"

// Adapter describes Bushi for Pi; core plans, writes and records.
type Adapter struct {
	// Dir is the resolved Pi agent directory, which also keys the install.
	Dir string
	// Version reads the installed Pi version.
	Version func(context.Context) (string, error)
	// Home holds the skills Pi shares with other agents.
	Home string
	// Cwd is the project doctor checks for entries that override Bushi's; empty skips those checks.
	Cwd string
	// EnvDir is PI_CODING_AGENT_DIR as the environment spells it.
	EnvDir string
	// WebSettings is the file pi-web-access reads its settings from; empty means the one in Dir.
	WebSettings string
}

func (a Adapter) RuntimeID() string       { return RuntimeID }
func (a Adapter) ConfigDir() string       { return a.Dir }
func (a Adapter) RenderVersion() int      { return RenderVersion }
func (a Adapter) Models() []content.Model { return nil }

// vocabulary names Pi's tools. Pi loads a skill by reading its file, and has no tool to delegate or to
// ask the user: subagent and ask_user are the names reserved for the ones Bushi's package will register.
var vocabulary = content.Vocabulary{
	Product:      "Pi",
	Agent:        "subagent",
	Skill:        "read",
	SkillFile:    true,
	Shell:        "bash",
	Ask:          "ask_user",
	FileEdit:     "edit, write",
	GeneralAgent: "general-purpose",
	Style:        "instructions",
}

// Features leaves the Memory section out: Engram's own Pi setup teaches its protocol. Pi gives MCP servers only to the
// main session.
func (a Adapter) Features() content.Features {
	return content.Features{NoMemorySection: true, NoAgentDocsLookup: true, Vocabulary: vocabulary}
}

// PermissionMode is zero: Pi has no permission mode setting.
func (a Adapter) PermissionMode(mode string) (plan.Desired, error) { return plan.Desired{}, nil }

// The Engram pieces below are empty: on Pi, engram setup only adds its package to settings.json.
func (a Adapter) EngramSetupKeys() []manifest.Entry              { return nil }
func (a Adapter) EngramPluginSetting() string                    { return "" }
func (a Adapter) EngramSetupFiles() []string                     { return nil }
func (a Adapter) EngramAllowRules() (string, []string, []string) { return "", nil, nil }
func (a Adapter) EngramMCP() (manifest.Entry, []string)          { return manifest.Entry{}, nil }
func (a Adapter) EngramPluginShipsMCP() bool                     { return false }
