package doctor

import (
	"fmt"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/install"
)

// companionFindings are warnings at most: Bushi works without the runtime's companion packages.
func companionFindings(a install.Adapter) []check.Finding {
	var out []check.Finding
	for _, c := range a.Companions() {
		f := check.Finding{ID: c.ID, Level: check.OK, Consumers: doctorOnly, Message: c.ID + " is installed"}
		if !c.Present {
			f.Level, f.Message, f.Remedy = check.Warn, fmt.Sprintf("%s is not installed, so %s are unavailable", c.ID, c.Provides), "run bushi install"
		}
		out = append(out, f)
	}
	return out
}
