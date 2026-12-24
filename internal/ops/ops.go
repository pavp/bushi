// Package ops is the one set of operations both the CLI commands and the TUI screens call.
package ops

import (
	"context"
	"io"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/selfupdate"
)

type Status struct {
	ConfigDir string
	// Runtime is the runtime ConfigDir belongs to, empty for Claude Code; RuntimeVersion is its installed
	// release, empty when it is unknown or Claude Code's; RuntimeProblem says why that release cannot take Bushi.
	Runtime, RuntimeVersion, RuntimeProblem string
	Version                                 string
	Installed                               bool
	// Current reports that the install was written by this bushi's content (the manifest digest matches).
	Current bool
	// Recorded lists the install directories the global record holds other than ConfigDir.
	Recorded []string
	// ShellDir is the config directory the shell that started bushi targets for Runtime; ShellNamesDir says a
	// variable of the shell names it, rather than the default directory.
	ShellDir      string
	ShellNamesDir bool
	// RecordPath is the global record's file; Candidates are the installs the selector offers: every
	// install the record lists, then the shell's target for each runtime in use when the record lacks it.
	RecordPath string
	Candidates []Candidate
	// Binary is this bushi's executable, the path the hooks it writes run.
	Binary string
	// Foreign is the other bushi binary ConfigDir's hooks run, empty as in Candidate.
	Foreign string
}

// Candidate is one install the selector offers. A Recorded candidate that is not Installed has lost its
// manifest; Shell marks the shell's own target. Foreign is the other bushi binary its hooks run, empty
// when they run this bushi or a bushi that is gone. Runtime is the runtime the record lists for it, or
// this bushi's own for the shell's unrecorded target.
type Candidate struct {
	Dir                string
	Runtime            string
	Installed, Current bool
	Recorded, Shell    bool
	Foreign            string
}

// InstallTarget is where the menu's Install can put Bushi for the runtime it is not on: the shell's directory
// for it. Version is that runtime's release when known; Problem says why it cannot take Bushi, and Command
// is what to run to fix it. An empty Dir offers nothing.
type InstallTarget struct {
	Candidate
	Version, Problem, Command string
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
	// CatalogErr is why the runtime's own model list could not be read.
	CatalogErr error
}

// Upgraded is what Upgrade did. Handoff is set when the binary was replaced: it starts the new binary,
// which takes over the global lock and converges the installs, and returns only when it could not.
// Reason and Command are set when Bushi cannot replace this install. Otherwise the installs were
// converged in this process: From and To are set when that followed a replacement.
type Upgraded struct {
	Handoff         func() error
	Reason, Command string
	From, To        string
	Converged       []string
	// Runtimes are the runtimes of the Converged installs; none reads as Claude Code.
	Runtimes []string
	Failed   []InstallFailure
	// Skipped are the recorded installs left alone because their hooks run another bushi.
	Skipped []selfupdate.Skipped
	// EngramFrom and EngramTo are set when engram changed version; Notes are its warnings.
	EngramFrom, EngramTo string
	Notes                []string
}

// InstallFailure is an install that could not be converged.
type InstallFailure struct {
	Dir string
	Err error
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
	// Upgrade replaces bushi with the latest release, or converges every recorded install when it is
	// current, writing its progress to out; an error carries the last line it wrote.
	Upgrade(out io.Writer) (Upgraded, error)
	Models() (Models, error)
	// Agents is what Models lists without the catalog, which a runtime may take seconds to answer.
	Agents() ([]Agent, error)
	// OtherRuntime is the install target for the runtime later calls are not pointed at.
	OtherRuntime() InstallTarget
	// EngramRestartPlan checks, read-only, whether the running Engram server can be restarted;
	// RestartEngram restarts it per p, writing its progress to out.
	EngramRestartPlan(ctx context.Context) engram.Plan
	RestartEngram(p engram.Plan, out io.Writer) error
	// Select points every later call, and the programs they start, at another install or target.
	Select(c Candidate) error
}
