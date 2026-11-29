package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/zones"
)

var (
	taskID          = regexp.MustCompile(`\bT\d+\b`)
	surfacesHeading = regexp.MustCompile(`(?im)^#+[ \t]+(?:allowed[ \t]+)?` + regexp.QuoteMeta(content.Sections.EditSurfaces) + `[ \t]*$`)
)

// PreToolUseAgent denies a bushi-writer launch whose prompt does not name the branch's task document, a
// task ID or its edit surfaces, and, from zone high on, one whose task document is older than the last
// source edit. Other agents pass. Each deny is also written to the zone log.
func PreToolUseAgent(in io.Reader, out io.Writer) error {
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	if input.ToolInput.SubagentType != "bushi-writer" {
		return nil
	}
	doc := branchDocument(input.Cwd)
	problems := promptProblems(input.ToolInput.Prompt, doc)
	dir, dirErr := configDir()
	var zone zones.Zone
	if dirErr == nil {
		zone, _ = zones.Current(dir, input.SessionID)
	}
	if doc != "" && zone.AtLeast(zones.High) && staleDocument(doc) {
		problems = append(problems, fmt.Sprintf("in context zone %s the task document %s must be newer than the last source edit: update the task document's ## Log, then launch again", zone, doc))
	}
	if len(problems) == 0 {
		return nil
	}
	reason := stamp("this bushi-writer launch was not run; fix each problem, then launch again:\n- %s", strings.Join(problems, "\n- "))
	if dirErr == nil {
		_ = zones.LogDenial(dir, zones.Observation{Time: time.Now(), Session: input.SessionID, Zone: zone, Denied: reason})
	}
	return json.NewEncoder(out).Encode(hookOutput{HookSpecificOutput: &hookSpecific{
		HookEventName: "PreToolUse", PermissionDecision: "deny", PermissionDecisionReason: limit(reason),
	}})
}

// promptProblems names the fix for each element a writer prompt lacks; without a task document the
// prompt carries the user's request instead of a document and task ID.
func promptProblems(prompt, doc string) []string {
	var problems []string
	if doc != "" {
		if ref := filepath.Join(taskdoc.Dir, filepath.Base(doc)); !strings.Contains(prompt, ref) {
			problems = append(problems, "name the task document "+ref+" (its absolute path in another worktree) and tell the writer to read it up to ## Log")
		}
		if !taskID.MatchString(prompt) {
			problems = append(problems, "name the task ID the writer works on, for example T2, with its spec IDs")
		}
	}
	if !surfacesHeading.MatchString(prompt) {
		problems = append(problems, "add a ## "+content.Sections.EditSurfaces+" section listing the paths the writer may change")
	}
	return problems
}

func branchDocument(cwd string) string {
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	paths, _ := filepath.Glob(filepath.Join(root, taskdoc.Dir, "*.md"))
	for _, path := range paths {
		if _, ok := ownedBy(path, branch); ok {
			return path
		}
	}
	return ""
}

// staleDocument reports whether the last source edit is newer than the task document. The last source
// edit is the later of the HEAD commit time and the newest modification time among changed, staged and
// untracked files outside .bushi/; it fails open when git cannot tell.
func staleDocument(doc string) bool {
	info, err := os.Stat(doc)
	if err != nil {
		return false
	}
	root := filepath.Dir(filepath.Dir(filepath.Dir(doc)))
	last, ok := lastSourceEdit(root)
	return ok && last.After(info.ModTime())
}

func lastSourceEdit(root string) (time.Time, bool) {
	ct, err := gitOutput(root, "log", "-1", "--format=%ct")
	if err != nil {
		return time.Time{}, false
	}
	secs, _ := strconv.ParseInt(ct, 10, 64)
	last := time.Unix(secs, 0)
	changed, _ := gitOutput(root, "ls-files", "-z", "--modified", "--others", "--exclude-standard")
	staged, _ := gitOutput(root, "diff", "--cached", "--name-only", "-z")
	for _, p := range strings.Split(changed+"\x00"+staged, "\x00") {
		if p == "" || strings.HasPrefix(p, ".bushi/") {
			continue
		}
		if info, err := os.Stat(filepath.Join(root, p)); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last, true
}
