package doctor

import (
	"fmt"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/hooklog"
)

const hookLogWindow = 7 * 24 * time.Hour

func hookLogFinding(configDir string, now time.Time) check.Finding {
	f := check.Finding{ID: "hook-log", Level: check.OK, Consumers: []check.Consumer{check.Doctor}}
	lines, err := hooklog.Since(configDir, now.Add(-hookLogWindow))
	switch {
	case err != nil:
		f.Level, f.Message = check.Warn, fmt.Sprintf("cannot read the hook log: %v", err)
	case len(lines) == 0:
		f.Message = "no hook errors in the last 7 days"
	default:
		f.Level = check.Warn
		noun := "errors"
		if len(lines) == 1 {
			noun = "error"
		}
		f.Message = fmt.Sprintf("%d hook %s in the last 7 days; last: %s", len(lines), noun, lines[len(lines)-1])
		f.Remedy = "hooks failed open, so their checks did not run; see " + hooklog.Path(configDir)
	}
	return f
}
