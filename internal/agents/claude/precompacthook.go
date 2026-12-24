package claude

import (
	"fmt"
	"os"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/taskdoc"
)

// OnPreCompact prints summary instructions that keep the task document of each of the session's worktrees (see
// sessionRoots), its current task and an open checkpoint through compaction; its stdout reaches the summary. It never
// blocks.
func OnPreCompact(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	if input.AgentType != "" {
		return agents.Decision{}, nil
	}
	text := ""
	for _, root := range sessionRoots(input) {
		text += summaryNote(root)
	}
	return agents.Decision{Text: text}, nil
}

// summaryNote names what a summary keeps of the task document of the branch checked out in root.
func summaryNote(root string) string {
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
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
		return fmt.Sprintf("Bushi: when summarizing, keep: the task document %s; the current task: %s; its next step: %s; %s.\n", path, current, next, checkpoint)
	}
	return ""
}
