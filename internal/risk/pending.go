package risk

import (
	"path/filepath"
	"slices"
)

// Pending is a risk an agent echoed in a command that runs commits, kept until those commits land: Parent is
// HEAD when the hook let the command run, Since how many entries HEAD's reflog held then (only later entries
// are the command's), Commits how many commits the command makes in that worktree.
type Pending struct {
	Parent  string `json:"parent"`
	Since   int    `json:"since"`
	Commits int    `json:"commits"`
	Items   []int  `json:"items"`
}

// PendingPath is a worktree's pending file, under its own git dir, since each worktree's HEAD moves alone.
func PendingPath(gitDir string) string {
	return filepath.Join(gitDir, "bushi", "risk-pending.json")
}

// LoadPending reads the pending declarations at path, oldest first. They never expire: a declaration waits for
// its commits however long the user takes to answer.
func LoadPending(path string) ([]Pending, error) {
	return loadList[Pending](path)
}

// RemovePending drops one stored entry equal to each of done, under the file's leaf lock; entries added since
// are left alone.
func RemovePending(path string, done ...Pending) error {
	return updateList(path, func(ps []Pending) []Pending {
		for _, d := range done {
			if i := slices.IndexFunc(ps, func(p Pending) bool {
				return p.Parent == d.Parent && p.Since == d.Since && p.Commits == d.Commits && slices.Equal(p.Items, d.Items)
			}); i >= 0 {
				ps = slices.Delete(ps, i, i+1)
			}
		}
		return ps
	})
}

// AddPending appends p under the file's leaf lock.
func AddPending(path string, p Pending) error {
	return updateList(path, func(ps []Pending) []Pending { return append(ps, p) })
}
