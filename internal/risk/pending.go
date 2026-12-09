package risk

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/pavp/bushi/internal/atomicfile"
)

// Pending is what the hook let through for a Bash command that runs commits, kept per worktree: ID is the
// command's tool_use_id, Since how many entries HEAD's reflog held at its pre-check (only later entries can
// be its commits), Until how many its post hook saw (0 while the command is open), Items the risk it
// echoed. A command that echoed none is Undeclared: it covers its commits so that no other command's
// declaration is the only one they get, and declares nothing.
type Pending struct {
	ID         string `json:"id"`
	Since      int    `json:"since"`
	Until      int    `json:"until,omitempty"`
	Items      []int  `json:"items"`
	Undeclared bool   `json:"undeclared,omitempty"`
}

// PendingPath is a worktree's pending file, under its own git dir, since each worktree's HEAD moves alone.
func PendingPath(gitDir string) string {
	return filepath.Join(gitDir, "bushi", "risk-pending.json")
}

// boundPath is the watermark beside the pending file.
func boundPath(pendingPath string) string {
	return filepath.Join(filepath.Dir(pendingPath), "risk-bound.json")
}

// LoadPending reads the pending declarations at path, oldest first. They never expire: a declaration waits for
// its command's post hook however long the user takes to answer.
func LoadPending(path string) ([]Pending, error) {
	return loadList[Pending](path)
}

// AddPending appends p under the file's leaf lock.
func AddPending(path string, p Pending) error {
	return updateList(path, func(ps []Pending) []Pending { return append(ps, p) })
}

// ClosePending ends the window of every open entry of command id at reflog length until, under the file's
// leaf lock. Until 0 means open, so until is at least 1.
func ClosePending(path, id string, until int) error {
	return updateList(path, func(ps []Pending) []Pending {
		for i := range ps {
			if ps[i].ID == id && ps[i].Until == 0 {
				ps[i].Until = max(until, 1)
			}
		}
		return ps
	})
}

// ViewPending runs view with the pending entries and the watermark, the reflog length up to which commits
// were bound, while holding the file's leaf lock, so a settle reads both and binds as one step. view must not
// take another lock.
func ViewPending(path string, view func(ps []Pending, bound int) error) error {
	unlock, err := atomicfile.Lock(path)
	if err != nil {
		return err
	}
	defer unlock()
	ps, err := loadList[Pending](path)
	if err != nil {
		return err
	}
	bound, err := loadBound(path)
	if err != nil {
		return err
	}
	return view(ps, bound)
}

// MarkBound records that commits below bound are bound and drops each closed entry whose window ends at or
// below it, under the file's leaf lock. A watermark never moves back unless reset says the reflog shrank.
func MarkBound(path string, bound int, reset bool) error {
	var failed error
	err := updateList(path, func(ps []Pending) []Pending {
		old, err := loadBound(path)
		if err == nil && !reset {
			bound = max(bound, old)
		}
		var b []byte
		if err == nil {
			b, err = json.Marshal(boundFile{bound})
		}
		if err == nil {
			_, err = atomicfile.Write(boundPath(path), append(b, '\n'), 0o644)
		}
		if err != nil {
			failed = err
			return ps
		}
		return slices.DeleteFunc(ps, func(p Pending) bool { return p.Until > 0 && p.Until <= bound })
	})
	return errors.Join(err, failed)
}

type boundFile struct {
	Bound int `json:"bound"`
}

func loadBound(pendingPath string) (int, error) {
	b, err := os.ReadFile(boundPath(pendingPath))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var f boundFile
	if err := json.Unmarshal(b, &f); err != nil {
		return 0, err
	}
	return f.Bound, nil
}
