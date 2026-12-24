package selfupdate

import (
	"fmt"
	"io"
)

// ConvergeAll converges every install in order; a failed directory is reported and the rest continue.
// Skipped is a recorded install an upgrade leaves alone because its hooks run another bushi.
type Skipped struct {
	Dir, Binary string
	// Plugin means a plugin runs that bushi there, as on OpenCode, instead of hooks.
	Plugin bool
}

// Runs starts the sentence that names Binary.
func (s Skipped) Runs() string {
	if s.Plugin {
		return "plugin runs"
	}
	return "hooks run"
}

func ConvergeAll(w io.Writer, dirs []string, converge func(dir string) error) (failed int) {
	for _, dir := range dirs {
		if err := converge(dir); err != nil {
			failed++
			fmt.Fprintf(w, "failed %s: %v\n", dir, err)
			continue
		}
		fmt.Fprintf(w, "converged %s\n", dir)
	}
	return failed
}
