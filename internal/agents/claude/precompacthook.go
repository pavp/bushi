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
	if path, src, ok := sessionDocument(input.Cwd); ok {
		current, next := "none open", "read the task document's last Log entries for what remains"
		if task, ok := currentTask(src); ok {
			current = task + " (the next undone, unparked task in slice order)"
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

// sessionDocument is the task document of the branch checked out at cwd.
func sessionDocument(cwd string) (path string, src []byte, ok bool) {
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", nil, false
	}
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", nil, false
	}
	for _, path := range branchDocuments(root, branch) {
		if src, err := os.ReadFile(path); err == nil {
			return path, src, true
		}
	}
	return "", nil, false
}

// currentTask names the next open task of a task document and its slice.
func currentTask(src []byte) (string, bool) {
	t, ok := taskdoc.NextTask(src)
	if !ok {
		return "", false
	}
	name := t.ID + " " + t.Name
	if row, ok := taskdoc.TaskSlice(src, t.ID); ok {
		name += fmt.Sprintf(", in slice %d %s", row.Number, row.Name)
	}
	return name, true
}
