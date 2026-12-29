package risk

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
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

// MaxDeclarations is how many declarations a store keeps: recording one past it drops the oldest, so the
// store stays small enough to read on every hook.
const MaxDeclarations = 5000

// StorePath is where a repository keeps its declarations: under the git common dir, so every worktree
// shares them and nothing lands in the history others read.
func StorePath(commonDir string) string {
	return filepath.Join(commonDir, "bushi", "risk.json")
}

// Load reads the declarations at path, oldest first; a missing store holds none.
func Load(path string) ([]Declaration, error) {
	return loadList[Declaration](path)
}

// RepoGit runs LoadRepo's read-only git query; a caller that memoizes git answers for one call replaces it.
var RepoGit = func(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

// LoadRepo reads the store of the repository at dir; a directory git cannot resolve holds none.
func LoadRepo(dir string) ([]Declaration, error) {
	common, err := RepoGit(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, nil
	}
	return Load(StorePath(common))
}

// Record stores d, replacing an earlier declaration of the same commit. It holds the store's lock as a
// leaf lock: nothing else is locked while it is held. A store it cannot read is left as it is.
func Record(path string, d Declaration) error {
	return write(path, d.SHA, d)
}

// RecordAll is Record for several commits in one write.
func RecordAll(path string, ds []Declaration) error {
	return updateList(path, func(decls []Declaration) []Declaration {
		decls = slices.DeleteFunc(decls, func(o Declaration) bool {
			return slices.ContainsFunc(ds, func(d Declaration) bool { return d.SHA == o.SHA })
		})
		decls = append(decls, ds...)
		return decls[max(0, len(decls)-MaxDeclarations):]
	})
}

// Amend stores d for the commit that rewrote old, replacing old's declaration: an amend keeps the author
// email and time but not the sha, and another commit sharing that key keeps its own.
func Amend(path, old string, d Declaration) error {
	if old == "" {
		return errors.New("amend of an unnamed commit")
	}
	return write(path, old, d)
}

func write(path, old string, d Declaration) error {
	if d.SHA == "" {
		return errors.New("declaration without a commit")
	}
	return updateList(path, func(decls []Declaration) []Declaration {
		decls = slices.DeleteFunc(decls, func(o Declaration) bool { return o.SHA == d.SHA || o.SHA == old })
		decls = append(decls, d)
		return decls[max(0, len(decls)-MaxDeclarations):]
	})
}

// Drop removes the declarations stored for the commits shas, under the store's lock: a declaration recorded
// since the caller read the store stays unless it names one of them. A store it cannot read is left as it is.
func Drop(path string, shas []string) error {
	if len(shas) == 0 {
		return nil
	}
	named := map[string]bool{}
	for _, sha := range shas {
		named[sha] = true
	}
	return updateList(path, func(decls []Declaration) []Declaration {
		return slices.DeleteFunc(decls, func(d Declaration) bool { return named[d.SHA] })
	})
}

// LookupCommit returns the items declared for a commit, ascending: those stored under its author email and
// time (see Lookup) together with those stored under its sha. Found says the store holds a declaration for it,
// a none included.
func LookupCommit(decls []Declaration, sha, email string, time int64) ([]int, bool) {
	items, found := Lookup(decls, email, time)
	for _, d := range decls {
		if d.SHA != sha {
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

// list is the JSON shape of the store and of the pending file.
type list[T any] struct {
	Declarations *[]T `json:"declarations"`
}

// loadList reads the list at path; a missing file holds none, and one of any other shape is an error.
func loadList[T any](path string) ([]T, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s list[T]
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := dec.Token(); s.Declarations == nil || err != io.EOF {
		return nil, fmt.Errorf("%s: not a risk declaration list", path)
	}
	return *s.Declarations, nil
}

// updateList rewrites the list at path with change under its lock, a leaf lock: nothing else is locked while
// it is held. A file it cannot read is left as it is.
func updateList[T any](path string, change func([]T) []T) error {
	unlock, err := atomicfile.Lock(path)
	if err != nil {
		return err
	}
	defer unlock()
	items, err := loadList[T](path)
	if err != nil {
		return err
	}
	items = change(items)
	b, err := json.MarshalIndent(list[T]{&items}, "", "  ")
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
