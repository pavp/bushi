package risk

import (
	"encoding/json"
	"errors"
	"fmt"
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
// declaration is the only one they get, and declares nothing. SinceAnchor and UntilAnchor are the reflog
// line at the last entry of each position, so that a reflog git rewrote, as gc or reflog expire do, is told
// from one that only grew.
type Pending struct {
	ID          string `json:"id"`
	Since       int    `json:"since"`
	SinceAnchor string `json:"since_anchor,omitempty"`
	Until       int    `json:"until,omitempty"`
	UntilAnchor string `json:"until_anchor,omitempty"`
	Items       []int  `json:"items"`
	Undeclared  bool   `json:"undeclared,omitempty"`
}

// same reports whether q is the entry p was read as, field for field.
func (p Pending) same(q Pending) bool {
	return p.ID == q.ID && p.Since == q.Since && p.SinceAnchor == q.SinceAnchor && p.Until == q.Until &&
		p.UntilAnchor == q.UntilAnchor && p.Undeclared == q.Undeclared && slices.Equal(p.Items, q.Items)
}

// Bound is the watermark: the first N entries of HEAD's reflog are bound, and Anchor is the reflog line of
// the last of them.
type Bound struct {
	N      int    `json:"bound"`
	Anchor string `json:"anchor,omitempty"`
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

// ClosePending ends the window of every open entry of command id at reflog length until, whose last line is
// anchor, under the file's leaf lock. Until 0 means open, so until is at least 1.
func ClosePending(path, id string, until int, anchor string) error {
	return updateList(path, func(ps []Pending) []Pending {
		for i := range ps {
			if ps[i].ID == id && ps[i].Until == 0 {
				ps[i].Until, ps[i].UntilAnchor = max(until, 1), anchor
			}
		}
		return ps
	})
}

// ViewPending runs view with the pending entries and the watermark while holding the file's leaf lock, so a
// settle reads both and binds as one step. view must not take another lock.
func ViewPending(path string, view func(ps []Pending, bound Bound) error) error {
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

// MarkBound records bound as the watermark and settles the entries of settled that the file still holds
// unchanged, under the file's leaf lock: a closed one is dropped, an open one now starts at bound. A
// watermark never moves back unless reset says the reflog it counted was rewritten.
func MarkBound(path string, bound Bound, reset bool, settled []Pending) error {
	var failed error
	err := updateList(path, func(ps []Pending) []Pending {
		old, err := loadBound(path)
		if err == nil && !reset && old.N > bound.N {
			bound = old
		}
		var b []byte
		if err == nil {
			b, err = json.Marshal(bound)
		}
		if err == nil {
			_, err = atomicfile.Write(boundPath(path), append(b, '\n'), 0o644)
		}
		if err != nil {
			failed = err
			return ps
		}
		kept := ps[:0]
		for _, p := range ps {
			if slices.ContainsFunc(settled, p.same) {
				if p.Until > 0 {
					continue
				}
				p.Since, p.SinceAnchor = bound.N, bound.Anchor
			}
			kept = append(kept, p)
		}
		return kept
	})
	return errors.Join(err, failed)
}

// CheckPending reads the pending file at path and its watermark without taking their lock, which would
// create a lock file where nothing is pending, and returns the file that cannot be read and why.
func CheckPending(path string) (string, error) {
	if _, err := LoadPending(path); err != nil {
		return path, err
	}
	if _, err := loadBound(path); err != nil {
		return boundPath(path), fmt.Errorf("%s: %w", boundPath(path), err)
	}
	return "", nil
}

func loadBound(pendingPath string) (Bound, error) {
	b, err := os.ReadFile(boundPath(pendingPath))
	if errors.Is(err, fs.ErrNotExist) {
		return Bound{}, nil
	}
	if err != nil {
		return Bound{}, err
	}
	var bound Bound
	if err := json.Unmarshal(b, &bound); err != nil {
		return Bound{}, err
	}
	return bound, nil
}
