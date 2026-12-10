package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
)

// patchIDsKept bounds the cached patch-ids; past it the cache keeps only the commits last asked for.
const patchIDsKept = 2000

// patchIDFile caches each commit's patch-id beside verifier.json, shared by every worktree; a commit's patch-id never changes.
func patchIDFile(dir string) (string, bool) {
	file, ok := verifierFile(dir)
	return filepath.Join(filepath.Dir(file), "patch-ids.json"), ok
}

// patchIDs returns the patch-id of each of shas (full SHAs) that has one: git patch-id --verbatim over a
// --binary diff, so a whitespace-only or binary change gives a new one. A merge or an empty commit has none,
// and neither has a commit git cannot read, so such a commit never matches another.
func patchIDs(root string, shas []string) map[string]string {
	file, ok := patchIDFile(root)
	cache := map[string]string{}
	if ok {
		if data, err := os.ReadFile(file); err == nil {
			_ = json.Unmarshal(data, &cache)
		}
	}
	ids := map[string]string{}
	var missing []string
	for _, sha := range shas {
		if id, hit := cache[sha]; !hit {
			missing = append(missing, sha)
		} else if id != "" {
			ids[sha] = id
		}
	}
	if len(missing) == 0 {
		return ids
	}
	computed, err := computePatchIDs(root, missing)
	if err != nil {
		return ids
	}
	for _, sha := range missing {
		// An empty id records a merge or an empty commit, so it is not computed again.
		cache[sha] = computed[sha]
		if computed[sha] != "" {
			ids[sha] = computed[sha]
		}
	}
	if len(cache) > patchIDsKept {
		kept := map[string]string{}
		for _, sha := range shas {
			if id, hit := cache[sha]; hit {
				kept[sha] = id
			}
		}
		cache = kept
	}
	if data, err := json.Marshal(cache); ok && err == nil && os.MkdirAll(filepath.Dir(file), 0o755) == nil {
		_, _ = atomicfile.Write(file, data, 0o644)
	}
	return ids
}

// computePatchIDs runs git patch-id --verbatim over the diffs of shas, with the diff options pinned so a
// user's configuration never changes an id: submodule ignore settings would hide a submodule pointer change and
// replace refs or grafts would lend one commit another's diff, giving two different changes one id; it fails when git
// cannot read one of them.
func computePatchIDs(root string, shas []string) (map[string]string, error) {
	log := exec.Command("git", "--no-replace-objects", "-C", root, "-c", "core.quotePath=true", "-c", "diff.suppressBlankEmpty=false",
		"-c", "log.showRoot=true", "log", "--stdin", "--no-walk=unsorted", "--no-merges", "-p", "--binary",
		"--no-color", "--no-ext-diff", "--ignore-submodules=none", "--submodule=short", "--no-textconv", "--no-renames", "--diff-algorithm=myers", "-U3",
		"--src-prefix=a/", "--dst-prefix=b/", "--format=commit %H")
	log.Env = append(os.Environ(), "GIT_GRAFT_FILE="+os.DevNull)
	log.Stdin = strings.NewReader(strings.Join(shas, "\n") + "\n")
	diffs, err := log.Output()
	if err != nil {
		return nil, err
	}
	patchID := exec.Command("git", "-C", root, "patch-id", "--verbatim")
	patchID.Stdin = bytes.NewReader(diffs)
	out, err := patchID.Output()
	if err != nil {
		return nil, err
	}
	ids := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if id, sha, ok := strings.Cut(line, " "); ok {
			ids[sha] = id
		}
	}
	return ids, nil
}
