package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pavp/bushi/internal/taskdoc"
)

// fieldLimit keeps each output field under Claude Code's 10,000-character cap on hook output fields.
const fieldLimit = 9500

type hookInput struct {
	Cwd       string `json:"cwd"`
	AgentType string `json:"agent_type"`
	ToolInput struct {
		FilePath string `json:"file_path"`
	} `json:"tool_input"`
}

type hookSpecific struct {
	HookEventName     string `json:"hookEventName"`
	AdditionalContext string `json:"additionalContext,omitempty"`
}

type hookOutput struct {
	Decision           string        `json:"decision,omitempty"`
	Reason             string        `json:"reason,omitempty"`
	HookSpecificOutput *hookSpecific `json:"hookSpecificOutput,omitempty"`
}

// PostToolUse validates a task document after a Write or Edit; any other file produces no output.
func PostToolUse(in io.Reader, out io.Writer) error {
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	path := input.ToolInput.FilePath
	if path != "" && !filepath.IsAbs(path) {
		path = filepath.Join(input.Cwd, path)
	}
	path = filepath.Clean(path)
	dir := filepath.Dir(path)
	if filepath.Ext(path) != ".md" || filepath.Base(dir) != "tasks" || filepath.Base(filepath.Dir(dir)) != ".bushi" {
		return nil
	}
	_ = taskdoc.EnsureExcluded(filepath.Dir(filepath.Dir(dir)))
	results, err := taskdoc.CheckDir(dir)
	if err != nil {
		return err
	}
	r, ok := results[path]
	if !ok {
		return nil
	}
	var o hookOutput
	name := strings.TrimSuffix(filepath.Base(path), ".md")
	if len(r.Errors) > 0 {
		o.Decision = "block"
		o.Reason = limit(fmt.Sprintf("Task document %s is invalid; fix it now:\n%s", path, r.Report(name)))
	}
	if len(r.Warnings) > 0 {
		var b strings.Builder
		fmt.Fprintf(&b, "Task document %s warnings:\n", path)
		for _, w := range r.Warnings {
			fmt.Fprintln(&b, w)
		}
		o.HookSpecificOutput = &hookSpecific{HookEventName: "PostToolUse", AdditionalContext: limit(b.String())}
	}
	if o.Decision == "" && o.HookSpecificOutput == nil {
		return nil
	}
	return json.NewEncoder(out).Encode(o)
}

// SessionStart announces the task document of the current branch, with its validation findings,
// so a fresh, resumed or compacted session knows it exists. Sessions started as an agent get nothing.
func SessionStart(in io.Reader, out io.Writer) error {
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	if input.AgentType != "" {
		return nil
	}
	root, err := gitOutput(input.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil
	}
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return nil
	}
	dir := filepath.Join(root, taskdoc.Dir)
	results, err := taskdoc.CheckDir(dir)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, path := range slices.Sorted(maps.Keys(results)) {
		src, err := os.ReadFile(path)
		if err != nil || !ownsBranch(taskdoc.FrontmatterValue(src, "branch"), branch) {
			continue
		}
		r := results[path]
		fmt.Fprintf(&b, "Active task document for branch %s: %s. Read it and reconcile it with the code and the evidence before continuing the next unfinished task.\n", branch, path)
		if len(r.Errors) > 0 {
			fmt.Fprintf(&b, "It is invalid; fix it first:\n%s", r.Report(strings.TrimSuffix(filepath.Base(path), ".md")))
		}
		for _, w := range r.Warnings {
			fmt.Fprintf(&b, "warning: %s\n", w)
		}
	}
	if b.Len() == 0 {
		return nil
	}
	_ = taskdoc.EnsureExcluded(root)
	return json.NewEncoder(out).Encode(hookOutput{HookSpecificOutput: &hookSpecific{HookEventName: "SessionStart", AdditionalContext: limit(b.String())}})
}

var sliceSuffix = regexp.MustCompile(`^-\d+-`)

// ownsBranch also matches a chain's slice branches, named <feature branch>-<n>-<slug>.
func ownsBranch(feature, current string) bool {
	rest, ok := strings.CutPrefix(current, feature)
	return feature != "" && ok && (rest == "" || sliceSuffix.MatchString(rest))
}

func gitOutput(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

func limit(s string) string {
	if len(s) <= fieldLimit {
		return s
	}
	cut := fieldLimit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n... (truncated; run bushi task check for the full list)"
}
