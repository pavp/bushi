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

// Base is the base-commit of the current branch's task document, else the merge-base with the default branch.
func Base(root string) string {
	branch, _ := exec.Command("git", "-C", root, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if results, err := taskdoc.CheckDir(filepath.Join(root, taskdoc.Dir)); err == nil {
		for _, p := range slices.Sorted(maps.Keys(results)) {
			src, err := os.ReadFile(p)
			if err == nil && taskdoc.Owns(taskdoc.FrontmatterValue(src, "branch"), strings.TrimSpace(string(branch))) {
				if c := taskdoc.FrontmatterValue(src, "base-commit"); c != "" {
					return c
				}
			}
		}
	}
	if out, err := exec.Command("git", "-C", root, "merge-base", "HEAD", taskdoc.DefaultBranch(root)).Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	return "HEAD"
}
