// Package ops is the one set of operations both the CLI commands and the TUI screens call.
package ops

import (
	"context"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/selfupdate"
)

type Status struct {
	ConfigDir string
	Version   string
	Installed bool
	// Current reports that the install was written by this bushi's content (the manifest digest matches).
	Current bool
	// Recorded lists the install directories the global record holds other than ConfigDir.
	Recorded []string
	// ShellDir is the config directory the shell that started bushi targets; ShellNamesDir says its
	// CLAUDE_CONFIG_DIR names it, rather than the default directory.
	ShellDir      string
	ShellNamesDir bool
	// RecordPath is the global record's file; Candidates are the installs the selector offers: every
	// install the record lists, then the shell's target when the record lacks it.
	RecordPath string
	Candidates []Candidate
}

// Candidate is one install the selector offers. A Recorded candidate that is not Installed has lost its
// manifest; Shell marks the shell's own target.
type Candidate struct {
	Dir                string
	Installed, Current bool
	Recorded, Shell    bool
}

type DoctorAll struct {
	RecordPath string
	Reports    []doctor.InstallReport
}

type Agent struct {
	Name     string
	Override config.AgentOverride
	// Role is the agent's one-line description.
	Role string
}

// Models is what the models screen shows; Warning is doctor's model-override warning, empty when none.
type Models struct {
	Agents  []Agent
	Catalog []content.Model
	Warning string
}

// Ops callers set only the request fields of install.Options (DryRun, opt-outs, Agent, Confirm, Out);
// the implementation fills the adapter, paths and Engram dependencies.
type Ops interface {
	Status() (Status, error)
	Install(opts install.Options) error
	Uninstall(opts install.Options) error
	Doctor(offline bool) (doctor.Report, error)
	DoctorAll(offline bool) (DoctorAll, error)
	CheckUpdate(ctx context.Context) (selfupdate.Report, error)
	Models() (Models, error)
	// Select points every later call, and the programs they start, at another config directory.
	Select(configDir string) error
}
