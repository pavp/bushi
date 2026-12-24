package doctor

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/hooklog"
)

// denialRepeats is how often a rule must refuse within the hook log window to be listed.
const denialRepeats = 3

func denialFinding(configDir string, now time.Time) check.Finding {
	f := check.Finding{ID: "hook-denials", Level: check.OK, Consumers: []check.Consumer{check.Doctor}}
	ds, err := hooklog.DenialsSince(configDir, now.Add(-hookLogWindow))
	if err != nil {
		f.Level, f.Message = check.Warn, fmt.Sprintf("cannot read the denial ledger: %v", err)
		return f
	}
	counts := map[string]int{}
	for _, d := range ds {
		if d.Notice {
			continue
		}
		counts[d.Rule]++
	}
	var repeated []string
	for _, r := range slices.Sorted(maps.Keys(counts)) {
		if counts[r] >= denialRepeats {
			repeated = append(repeated, fmt.Sprintf("%s %d", r, counts[r]))
		}
	}
	if len(repeated) == 0 {
		f.Message = "no hook rule refused a call 3 or more times in the last 7 days"
		return f
	}
	f.Level = check.Warn
	f.Message = "hook rules that refused a call 3 or more times in the last 7 days: " + strings.Join(repeated, ", ")
	f.Remedy = "a rule that keeps refusing points at a prompt or a habit to change; see " + hooklog.DenialsPath(configDir)
	return f
}
