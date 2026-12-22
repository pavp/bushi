package claude

import (
	"fmt"
	"os"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/taskdoc"
)

// OnPreCompact prints summary instructions that keep the branch's task document, its current task and
// an open checkpoint through compaction; its stdout reaches the summary. It never blocks.
// A runtime that takes no such instructions sends the event once compacted, with Source "compact".
func OnPreCompact(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	if input.AgentType != "" {
		return agents.Decision{}, nil
	}
	root, err := gitOutput(input.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return agents.Decision{}, nil
	}
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return agents.Decision{}, nil
	}
	for _, path := range branchDocuments(root, branch) {
		src, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		current, next := "none open", "read the task document's last Log entries for what remains"
		if t, ok := taskdoc.NextTask(src); ok {
			current = t.ID + " " + t.Name
			if row, ok := taskdoc.TaskSlice(src, t.ID); ok {
				current += fmt.Sprintf(", in slice %d %s", row.Number, row.Name)
			}
			current += " (the next undone, unparked task in slice order)"
			next = "read the task document up to ## Log and its last Log entries, then continue that task"
		}
		checkpoint := "there is no open checkpoint"
		if id, text, open := taskdoc.OpenCheckpoint(src); open {
			checkpoint = fmt.Sprintf("the open checkpoint %s: %s (the user asked to stop there: wait for the user's next message before continuing)", id, text)
		}
		lead := "when summarizing, keep"
		if input.Source == "compact" {
			lead = "this session was just compacted; go on from"
		}
		return agents.Decision{Text: fmt.Sprintf("Bushi: %s: the task document %s; the current task: %s; its next step: %s; %s.\n", lead, path, current, next, checkpoint)}, nil
	}
	return agents.Decision{}, nil
}
