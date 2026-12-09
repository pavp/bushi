package risk

import "path/filepath"

// Pending is a risk an agent echoed in a command that runs commits, kept until those commits land: Parent is
// HEAD when the hook let the command run, Commits how many commits the command makes in that worktree.
type Pending struct {
	Parent  string `json:"parent"`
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

// AddPending appends p under the file's leaf lock.
func AddPending(path string, p Pending) error {
	return updateList(path, func(ps []Pending) []Pending { return append(ps, p) })
}
