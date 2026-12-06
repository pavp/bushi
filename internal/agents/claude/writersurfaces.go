package claude

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pavp/bushi/internal/content"
)

var (
	agentIDForm  = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	leadingCodes = regexp.MustCompile("^(?:`([^`]+)`[ \t,;]*)+")
	codeSpan     = regexp.MustCompile("`([^`]+)`")
)

// surfaceEntries returns the paths an edit-surfaces section body lists: the backticked paths a line
// starts with, or else its first word without bold markers, quotes or trailing punctuation, so
// "- \`a.go\`, \`a_test.go\` (new)" lists a.go and a_test.go and "- **docs/***" lists docs/*.
func surfaceEntries(body string) []string {
	var out []string
	for _, line := range strings.Split(body, "\n") {
		line = listMarker.ReplaceAllString(strings.TrimSpace(line), "")
		if lead := leadingCodes.FindString(line); lead != "" {
			for _, m := range codeSpan.FindAllStringSubmatch(lead, -1) {
				if e := strings.TrimSpace(m[1]); e != "" {
					out = append(out, e)
				}
			}
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		e := strings.TrimRight(fields[0], ",;:")
		if len(e) > 4 && strings.HasPrefix(e, "**") && strings.HasSuffix(e, "**") {
			e = e[2 : len(e)-2]
		}
		if e = strings.Trim(e, "\"'"); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// surfaceCovers reports whether entry, a repository-relative path, directory or glob, covers rel, a
// slash-separated path relative to the repository root: rel or one of its parent directories is the
// entry or matches it as a glob, or, for a glob without a slash such as *_test.go, rel's file name matches it.
func surfaceCovers(entry, rel string) bool {
	entry = path.Clean(entry)
	if !strings.Contains(entry, "/") && strings.ContainsAny(entry, "*?[") {
		if ok, _ := path.Match(entry, path.Base(rel)); ok {
			return true
		}
	}
	for p := rel; p != "."; p = path.Dir(p) {
		if p == entry {
			return true
		}
		if ok, _ := path.Match(entry, p); ok {
			return true
		}
	}
	return false
}

// surfaceRefusal refuses, inside a bushi-writer, an edit of a path inside the repository that the last
// edit-surfaces section of the writer's launch prompt does not cover. The prompt is the first user entry
// of the writer's own transcript, <parent transcript without .jsonl>/subagents/agent-<agent_id>.jsonl;
// when it or its section cannot be read, the edit passes.
func surfaceRefusal(input hookInput, file string) string {
	if input.AgentType != "bushi-writer" || file == "" || input.TranscriptPath == "" || !agentIDForm.MatchString(input.AgentID) {
		return ""
	}
	prompt, ok := firstUserText(filepath.Join(strings.TrimSuffix(input.TranscriptPath, ".jsonl"), "subagents", "agent-"+input.AgentID+".jsonl"))
	if !ok {
		return ""
	}
	body, ok := surfacesSection(prompt)
	if !ok {
		return ""
	}
	top, err := gitOutput(input.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	root := resolveMissing(top)
	rel, err := filepath.Rel(root, resolveMissing(joinDir(input.Cwd, file)))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	rel = filepath.ToSlash(rel)
	var entries []string
	if !editsNothing(body) {
		entries = surfaceEntries(body)
	}
	for _, e := range entries {
		if surfaceCovers(e, rel) {
			return ""
		}
	}
	listed := "none"
	if len(entries) > 0 {
		listed = strings.Join(entries, ", ")
	}
	return fmt.Sprintf("this edit was not run: %s is outside this writer's ## %s (%s); stop and return this exact path to the parent with the reason it is needed", rel, content.Sections.EditSurfaces, listed)
}

// firstUserText returns the text of the transcript's first user entry.
func firstUserText(transcript string) (string, bool) {
	f, err := os.Open(transcript)
	if err != nil {
		return "", false
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadBytes('\n')
		var e struct {
			Type    string `json:"type"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &e) == nil && e.Type == "user" {
			var text string
			if json.Unmarshal(e.Message.Content, &text) == nil {
				return text, true
			}
			var blocks []struct{ Type, Text string }
			if json.Unmarshal(e.Message.Content, &blocks) != nil {
				return "", false
			}
			var parts []string
			for _, b := range blocks {
				if b.Type == "text" {
					parts = append(parts, b.Text)
				}
			}
			return strings.Join(parts, "\n"), true
		}
		if err != nil {
			return "", false
		}
	}
}
