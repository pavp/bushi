package claude

import (
	"fmt"
	"strings"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/zones"
)

// OnContextReport tells the user, and only the user, how full the session's context is, where the branch's task
// stands and what still runs in the background. It records no zone.
func OnContextReport(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	lines := usageReport(input)
	if path, src, ok := sessionDocument(input.Cwd); ok {
		task, open := currentTask(src)
		if !open {
			task = "none open"
		}
		lines = append(lines, "Task document: "+path, "Current task: "+task)
		if id, text, open := taskdoc.OpenCheckpoint(src); open {
			lines = append(lines, "Open checkpoint: "+id+" "+text)
		}
	} else {
		lines = append(lines, "Task document: none for this branch")
	}
	if len(input.Jobs) > 0 {
		lines = append(lines, "Running in the background:")
	}
	for _, job := range input.Jobs {
		lines = append(lines, "  "+job)
	}
	return agents.Decision{UserMessage: strings.Join(lines, "\n")}, nil
}

func usageReport(input agents.Event) []string {
	product, u := hostOf(input).Product, input.Usage
	if u == nil {
		return []string{"Context: " + product + " does not know this model's context window"}
	}
	used := "Context: not known until the next answer"
	if !u.Unmeasured {
		window := zones.Window{Tokens: u.Window, Source: u.Source}
		zone := zones.Classify(u.Used, zones.Limits{Window: u.Window, Backstop: backstopK(hookConfig(input.StateDir), window) * 1000})
		used = fmt.Sprintf("Context: %dK of %dK tokens (%d%%), zone %s", u.Used/1000, u.Window/1000, u.Used*100/u.Window, zone)
	}
	if u.CompactsAt == nil {
		return []string{used, "Automatic compaction is off"}
	}
	return []string{used, fmt.Sprintf("%s compacts this session at %dK tokens", product, *u.CompactsAt/1000)}
}
