package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/pavp/bushi/internal/taskdoc"
)

// fieldLimit keeps each output field under Claude Code's 10,000-character cap on hook output fields.
const fieldLimit = 9500

type hookInput struct {
	Cwd       string `json:"cwd"`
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
