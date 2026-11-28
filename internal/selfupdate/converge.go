package selfupdate

import (
	"fmt"
	"io"
)

// ConvergeAll converges every install in order; a failed directory is reported and the rest continue.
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
