package pi

import (
	"fmt"

	"github.com/pavp/bushi/internal/agents"
)

// maxRunningJobs is how many background commands one session runs at a time.
const maxRunningJobs = 25

// CheckBackground refuses a background command that Pi could not keep running, or one too many; refused reports
// whether it did.
func CheckBackground(e agents.Event) (d agents.Decision, refused bool) {
	const rule = "background-command"
	switch {
	case !e.Tool.RunInBackground:
		return agents.Decision{}, false
	case e.OneAnswer:
		return refuse(e, rule, "in this mode Pi ends after one answer, which would stop the command before it finishes: run it with bash and wait for it"), true
	case e.RunningJobs >= maxRunningJobs:
		return refuse(e, rule, fmt.Sprintf("%d background commands already run, and the limit is %d: wait for one to end or stop one, then run it again", e.RunningJobs, maxRunningJobs)), true
	}
	return agents.Decision{}, false
}
