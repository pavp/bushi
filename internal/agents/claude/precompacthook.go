package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"

	"github.com/pavp/bushi/internal/taskdoc"
)

// PreCompact prints summary instructions that keep the branch's task document, its current task and
// an open checkpoint through compaction; its stdout reaches the summary. It never blocks.
func PreCompact(in io.Reader, out io.Writer) error {
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	if input.AgentType != "" {
		return nil
	}
	root, err := gitOutput(input.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil
	}
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return nil
	}
	paths, _ := filepath.Glob(filepath.Join(root, taskdoc.Dir, "*.md"))
	for _, path := range paths {
		src, ok := ownedBy(path, branch)
		if !ok {
			continue
		}
		current, next := "none open", "read the task document's last Log entries for what remains"
		if t, ok := taskdoc.NextTask(src); ok {
			current = t.ID + " " + t.Name + " (the next undone, unparked task in slice order)"
			next = "read the task document up to ## Log and its last Log entries, then continue that task"
		}
		checkpoint := "there is no open checkpoint"
		if id, text, open := taskdoc.OpenCheckpoint(src); open {
			checkpoint = fmt.Sprintf("the open checkpoint %s: %s (the user asked to stop there: wait for the user's next message before continuing)", id, text)
		}
		_, err := fmt.Fprintf(out, "Bushi: when summarizing, keep: the task document %s; the current task: %s; its next step: %s; %s.\n", path, current, next, checkpoint)
		return err
	}
	return nil
}
