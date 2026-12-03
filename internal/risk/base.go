package risk

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/taskdoc"
)

// Base is the base-commit of the first of docs that names one, else the merge-base with the default branch.
// Without docs, it reads the documents in root's .bushi/tasks that own the current branch.
func Base(root string, docs ...string) string {
	if len(docs) == 0 {
		docs = ownDocuments(root)
	}
	for _, p := range docs {
		if src, err := os.ReadFile(p); err == nil {
			if c := taskdoc.FrontmatterValue(src, "base-commit"); c != "" {
				return c
			}
		}
	}
	if out, err := exec.Command("git", "-C", root, "merge-base", "HEAD", taskdoc.DefaultBranch(root)).Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return "HEAD"
}

func ownDocuments(root string) []string {
	branch, _ := exec.Command("git", "-C", root, "rev-parse", "--abbrev-ref", "HEAD").Output()
	results, err := taskdoc.CheckDir(filepath.Join(root, taskdoc.Dir))
	if err != nil {
		return nil
	}
	var docs []string
	for _, p := range slices.Sorted(maps.Keys(results)) {
		src, err := os.ReadFile(p)
		if err == nil && taskdoc.Owns(taskdoc.FrontmatterValue(src, "branch"), strings.TrimSpace(string(branch))) {
			docs = append(docs, p)
		}
	}
	return docs
}
