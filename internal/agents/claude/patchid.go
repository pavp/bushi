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
// The file is not patch-ids.json: those ids held passive docs paths' context, which these do not.
func patchIDFile(dir string) (string, bool) {
	file, ok := verifierFile(dir)
	return filepath.Join(filepath.Dir(file), "patch-ids-v2.json"), ok
}

// patchIDs returns the patch-id of each of shas (full SHAs) that has one: git patch-id --verbatim over a
// --binary diff, so a whitespace-only or binary change gives a new one. A commit touching passive docs (see
// docsPaths) joins the patch-id of its other paths with that of its docs paths taken without context, so a
// rebase that only moves the lines around a docs change keeps it. A merge or an empty commit has none,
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
	docs := docsPaths(root, shas)
	if len(docs) == 0 {
		return patchIDsOf(root, shas, "-U3")
	}
	code := []string{"--", "."}
	only := []string{"--"}
	for _, p := range docs {
		code = append(code, ":(exclude,literal)"+p)
		only = append(only, ":(literal)"+p)
	}
	codeIDs, err := patchIDsOf(root, shas, "-U3", code...)
	if err != nil {
		return nil, err
	}
	docIDs, err := patchIDsOf(root, shas, "-U0", only...)
	if err != nil {
		return nil, err
	}
	ids := codeIDs
	for sha, d := range docIDs {
		ids[sha] = codeIDs[sha] + "+docs:" + d
	}
	return ids, nil
}

// proseExts are the extensions of prose files; instructionNames and instructionDirs name the text an agent
// follows, and testDirs the paths of tests: none of those is passive documentation, whatever its attributes.
var (
	proseExts        = map[string]bool{".md": true, ".markdown": true, ".mdx": true, ".txt": true, ".rst": true, ".adoc": true}
	instructionNames = map[string]bool{"SKILL.md": true, "CLAUDE.md": true, "CLAUDE.local.md": true, "AGENTS.md": true, "GEMINI.md": true, "copilot-instructions.md": true}
	instructionDirs  = map[string]bool{"agents": true, "skills": true, "prompts": true, "commands": true, "output-styles": true, ".claude": true, ".cursor": true, ".github": true}
	testDirs         = map[string]bool{"test": true, "tests": true, "testdata": true, "__tests__": true}
)

// docsPaths returns the paths shas change that are passive documentation: a prose file, not instruction text or a
// test, marked linguist-documentation in the default branch's attributes, so a commit cannot mark its own paths.
// Without a default branch or readable attributes it returns none, and every path keeps its context.
func docsPaths(root string, shas []string) []string {
	source := landedRef(root)
	if source == "" {
		return nil
	}
	changed, err := gitInput(root, strings.Join(shas, "\n")+"\n", "--no-replace-objects", "diff-tree", "--stdin", "-r", "--no-commit-id", "--name-only", "--no-renames", "-z")
	if err != nil {
		return nil
	}
	var candidates []string
	seen := map[string]bool{}
	for _, p := range strings.Split(changed, "\x00") {
		if p == "" || seen[p] || !proseExts[strings.ToLower(filepath.Ext(p))] || instructionNames[filepath.Base(p)] || strings.Contains(filepath.Base(p), "_test.") {
			continue
		}
		seen[p] = true
		special := false
		for _, dir := range strings.Split(filepath.Dir(p), "/") {
			special = special || instructionDirs[dir] || testDirs[dir]
		}
		if !special {
			candidates = append(candidates, p)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	out, err := sourceAttrs(root, source, candidates)
	if err != nil {
		return nil
	}
	var docs []string
	f := strings.Split(out, "\x00")
	for i := 0; i+2 < len(f); i += 3 {
		if f[i+2] == "set" || f[i+2] == "true" {
			docs = append(docs, f[i])
		}
	}
	return docs
}

// sourceAttrs runs git check-attr linguist-documentation on paths as source's tree sets it, and nothing else: git also
// reads $GIT_DIR/info/attributes, core.attributesFile and the system file, which change without a commit, so it
// runs against an empty repository that borrows root's objects, made without a template (a template can hold
// info/attributes), with those files turned off.
func sourceAttrs(root, source string, paths []string) (string, error) {
	tree, err := gitOutput(root, "rev-parse", "--verify", "--quiet", source+"^{tree}")
	if err != nil {
		return "", err
	}
	objects, err := gitOutput(root, "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return "", err
	}
	empty, err := os.MkdirTemp("", "bushi-attrs-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(empty)
	if err := exec.Command("git", "init", "-q", "--bare", "--template=", empty).Run(); err != nil {
		return "", err
	}
	cmd := exec.Command("git", "--git-dir="+empty, "-c", "core.attributesFile="+os.DevNull, "check-attr", "--source="+tree, "--stdin", "-z", "linguist-documentation")
	cmd.Env = append(os.Environ(), "GIT_ALTERNATE_OBJECT_DIRECTORIES="+objects, "GIT_ATTR_NOSYSTEM=1", "GIT_CONFIG_NOSYSTEM=1")
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	out, err := cmd.Output()
	return string(out), err
}

// patchIDsOf runs git patch-id --verbatim over the diffs of shas with context lines of the given -U option,
// limited to pathspec when it is not empty; a commit with no change there has no patch-id.
func patchIDsOf(root string, shas []string, context string, pathspec ...string) (map[string]string, error) {
	log := exec.Command("git", "--no-replace-objects", "-C", root, "-c", "core.quotePath=true", "-c", "diff.suppressBlankEmpty=false",
		"-c", "log.showRoot=true", "log", "--stdin", "--no-walk=unsorted", "--no-merges", "-p", "--binary",
		"--no-color", "--no-ext-diff", "--ignore-submodules=none", "--submodule=short", "--no-textconv", "--no-renames", "--diff-algorithm=myers", context,
		"--src-prefix=a/", "--dst-prefix=b/", "--format=commit %H")
	log.Args = append(log.Args, pathspec...)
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
