package claude

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
)

// patchIDsKept bounds the cached patch-ids; past it the cache keeps only the commits last asked for.
const patchIDsKept = 2000

// patchIDFile caches each commit's patch-id beside verifier.json, shared by every worktree; a commit's patch-id never changes.
// The name changes with what an id holds: v2 ids held the lines around code changes.
func patchIDFile(dir string) (string, bool) {
	file, ok := verifierFile(dir)
	return filepath.Join(filepath.Dir(file), "patch-ids-v3.json"), ok
}

// patchIDs returns the patch-id of each of shas (full SHAs) that has one: git patch-id --verbatim over the lines it
// adds and removes, without the lines around them, so a rebase that only moves those keeps it while a whitespace-only
// or binary change gives a new one. A merge's is that of what its resolution changed. An empty commit, a clean
// merge and a commit git cannot read have none, so they never match another.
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
		// An empty id records an empty commit or a clean merge, so it is not computed again.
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

// computePatchIDs returns the patch-id of each of shas with a change of its own; it fails when git cannot read one of them.
func computePatchIDs(root string, shas []string) (map[string]string, error) {
	ids, err := patchIDsOf(root, shas, "--no-merges")
	if err != nil {
		return nil, err
	}
	// git before 2.36 has no --remerge-diff: its merges get no patch-id, so a rewritten one counts again.
	if merges, err := patchIDsOf(root, shas, "--merges", "--remerge-diff"); err == nil {
		maps.Copy(ids, merges)
	}
	return ids, nil
}

// mergeLabels are the parts of a --remerge-diff that name commits, so they change with every rewrite: the labels
// of the conflict markers, and the lines that say why a path conflicts.
var mergeLabels = regexp.MustCompile(`(?m)^remerge .*\n|^([-+](?:<{7,}|>{7,}|\|{7,})) .*$`)

// patchIDsOf runs git patch-id --verbatim over the diffs of the shas that kind, git log options, selects. The diff
// options are pinned so a user's configuration never changes an id: submodule ignore settings would hide a submodule
// pointer change, and replace refs or grafts would lend one commit another's diff, giving two different changes one id.
func patchIDsOf(root string, shas []string, kind ...string) (map[string]string, error) {
	log := exec.Command("git", "--no-replace-objects", "-C", root, "-c", "core.quotePath=true", "-c", "diff.suppressBlankEmpty=false",
		"-c", "log.showRoot=true", "log", "--stdin", "--no-walk=unsorted", "-p", "--binary",
		"--no-color", "--no-ext-diff", "--ignore-submodules=none", "--submodule=short", "--no-textconv", "--no-renames", "--diff-algorithm=myers",
		"-U0", "--inter-hunk-context=0", "--indent-heuristic", "--src-prefix=a/", "--dst-prefix=b/", "--format=commit %H")
	log.Args = append(log.Args, kind...)
	log.Env = append(os.Environ(), "GIT_GRAFT_FILE="+os.DevNull)
	log.Stdin = strings.NewReader(strings.Join(shas, "\n") + "\n")
	diffs, err := log.Output()
	if err != nil {
		return nil, err
	}
	patchID := exec.Command("git", "-C", root, "patch-id", "--verbatim")
	if slices.Contains(kind, "--remerge-diff") {
		diffs = mergeLabels.ReplaceAll(diffs, []byte("$1"))
	}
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
