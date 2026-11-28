// Package ops is the one set of operations both the CLI commands and the TUI screens call.
package ops

import (
	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/install"
)

type Status struct {
	ConfigDir string
	Version   string
	Installed bool
}

type DoctorAll struct {
	RecordPath string
	Reports    []doctor.InstallReport
}

// Ops callers set only the request fields of install.Options (DryRun, opt-outs, Agent, Confirm, Out);
// the implementation fills the adapter, paths and Engram dependencies.
type Ops interface {
	Status() (Status, error)
	Install(opts install.Options) error
	Uninstall(opts install.Options) error
	Doctor(offline bool) (doctor.Report, error)
	DoctorAll(offline bool) (DoctorAll, error)
}
