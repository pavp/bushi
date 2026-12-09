package risk

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
)

// Declaration is the risk a commit was declared with, keyed by its author email and author time, which a
// rebase or cherry-pick keeps; SHA is the commit it was bound to, so a later record of that commit replaces it.
// No items is "Risk: none".
type Declaration struct {
	Email string `json:"email"`
	Time  int64  `json:"time"`
	SHA   string `json:"sha"`
	Items []int  `json:"items"`
}

type store struct {
	Declarations []Declaration `json:"declarations"`
}

// StorePath is where a repository keeps its declarations: under the git common dir, so every worktree
// shares them and nothing lands in the history others read.
func StorePath(commonDir string) string {
	return filepath.Join(commonDir, "bushi", "risk.json")
}

// Load reads the declarations at path, oldest first; a missing store holds none.
func Load(path string) ([]Declaration, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s store
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s.Declarations, nil
}

// Record stores d, replacing an earlier declaration of the same commit. It holds the store's lock as a
// leaf lock: nothing else is locked while it is held. A store it cannot read is left as it is.
func Record(path string, d Declaration) error {
	unlock, err := atomicfile.Lock(path)
	if err != nil {
		return err
	}
	defer unlock()
	decls, err := Load(path)
	if err != nil {
		return err
	}
	decls = slices.DeleteFunc(decls, func(o Declaration) bool { return o.SHA == d.SHA })
	b, err := json.MarshalIndent(store{append(decls, d)}, "", "  ")
	if err != nil {
		return err
	}
	_, err = atomicfile.Write(path, append(b, '\n'), 0o644)
	return err
}

// Lookup returns the items declared for the commit authored by email at time, ascending. Distinct commits
// can share that key, so it returns the union of their items, never fewer than any one of them declared.
func Lookup(decls []Declaration, email string, time int64) ([]int, bool) {
	var items []int
	found := false
	for _, d := range decls {
		if d.Time != time || !strings.EqualFold(d.Email, email) {
			continue
		}
		found = true
		for _, i := range d.Items {
			if !slices.Contains(items, i) {
				items = append(items, i)
			}
		}
	}
	slices.Sort(items)
	return items, found
}
