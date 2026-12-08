package claude

import (
	"errors"
	"io/fs"
	"os"
	"slices"
)

// DropGateKeys removes the plan gate's entry for doc, found by its resolved path as the gate keys it (also
// after doc has moved away), and every entry whose document no longer exists, which the gate would
// otherwise fail to read. Entries of documents that still exist are never touched. It returns the removed
// keys, sorted; dryRun reports them without writing. A missing state file or key is not an error.
func DropGateKeys(repo, doc string, dryRun bool) ([]string, error) {
	file, ok := planGateFile(repo)
	if !ok {
		return nil, nil
	}
	if !dryRun {
		defer lockState(file)()
	}
	st, err := loadPlanGate(file)
	if err != nil {
		return nil, err
	}
	archived := resolveMissing(doc)
	var removed []string
	for k := range st {
		if _, err := os.Stat(k); k == archived || errors.Is(err, fs.ErrNotExist) {
			removed = append(removed, k)
		}
	}
	if len(removed) == 0 {
		return nil, nil
	}
	slices.Sort(removed)
	if dryRun {
		return removed, nil
	}
	for _, k := range removed {
		delete(st, k)
	}
	return removed, savePlanGate(file, "task archive", st)
}
