package claude

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/sessionstate"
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
		if e := surfaceWord(fields[0]); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// surfaceWord is a surfaces line's first word as an entry: trailing punctuation, bold and quotes removed.
func surfaceWord(word string) string {
	e := strings.TrimRight(word, ",;:")
	if len(e) > 4 && strings.HasPrefix(e, "**") && strings.HasSuffix(e, "**") {
		e = e[2 : len(e)-2]
	}
	return strings.Trim(e, "\"'")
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

// surfaceRefusal refuses, inside a bushi-writer, an edit of a path inside the repository, or inside any when the
// session is in none, that the last edit-surfaces section of the writer's launch prompt, or of the last parent
// message that re-sent one, does not cover; an entry covering the whole repository grants nothing there, and a refusal under a section the
// launch check would refuse tells the writer to have the parent fix it. When the section cannot be read (see writerSection), the edit passes.
func surfaceRefusal(input agents.Event, file string) string {
	if input.AgentType != "bushi-writer" || file == "" || !agentIDForm.MatchString(input.AgentID) {
		return ""
	}
	body, ok := writerSection(input)
	if !ok {
		return ""
	}
	names, whole := surfaceNames(input.Cwd, resolveMissing(joinDir(input.Cwd, file)))
	if len(names) == 0 {
		return ""
	}
	rel := names[0]
	problems := surfacesProblems(body)
	var entries []string
	if !editsNothing(body) {
		for _, e := range surfaceEntries(body) {
			switch {
			case coversRepo(e):
			case whole != "" && surfaceCovers(e, whole):
				// From the session's directory it grants nothing, yet it may name a file from the repository.
				if slices.ContainsFunc(names[1:], func(name string) bool { return surfaceCovers(e, name) }) {
					return ""
				}
				problems = append(problems, wholeRepoProblem(e))
			case slices.ContainsFunc(names, func(name string) bool { return surfaceCovers(e, name) }):
				return ""
			default:
				entries = append(entries, e)
			}
		}
	}
	listed := "none"
	if len(entries) > 0 {
		listed = strings.Join(entries, ", ")
	}
	msg := fmt.Sprintf("this edit was not run: %s is outside this writer's ## %s (%s); stop and return this exact path to the parent with the reason it is needed", rel, content.Sections.EditSurfaces, listed)
	if len(problems) > 0 {
		msg += "; also tell the parent to re-send the section fixed, since this check does not honor it as written: " + strings.Join(problems, "; ")
	}
	return msg
}

// surfacesKind holds the edit-surfaces section of each writer whose runtime keeps no transcript Bushi can read.
const surfacesKind = "writer-surfaces"

// recordSurfaces keeps the edit-surfaces section of what a writer is asked; a message without one changes nothing.
func recordSurfaces(input agents.Event) error {
	body, ok := surfacesSection(input.Prompt)
	if !ok || input.StateDir == "" {
		return nil
	}
	return sessionstate.Put(input.StateDir, surfacesKind, input.AgentID, body, time.Now())
}

// agentTranscript is the transcript of the subagent an event came from, which names its parent's.
func agentTranscript(input agents.Event) string {
	return filepath.Join(strings.TrimSuffix(input.TranscriptPath, ".jsonl"), "subagents", "agent-"+input.AgentID+".jsonl")
}

// writerSection is the body of the writer's last edit-surfaces section: from its own transcript, or as recordSurfaces kept it when the event names no transcript.
func writerSection(input agents.Event) (string, bool) {
	if input.TranscriptPath == "" {
		if input.StateDir == "" {
			return "", false
		}
		body, ok, _ := sessionstate.Get(input.StateDir, surfacesKind, input.AgentID)
		return body, ok
	}
	prompt, ok := surfacesPrompt(agentTranscript(input))
	if !ok {
		return "", false
	}
	return surfacesSection(prompt)
}

// surfaceNames are the paths a surfaces entry may name abs by, the one a refusal shows first: relative to the
// worktree fileWorktree finds or, from a cwd in no repository, to cwd and to every repository around abs. whole is
// then a path from cwd, as the first name is, that only an entry covering the whole repository covers. No name means abs is not held.
func surfaceNames(cwd, abs string) (names []string, whole string) {
	if cwd != "" && !inRepository(cwd) {
		outer := ""
		for dir := filepath.Dir(abs); ; dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				outer = dir
				rel, _ := relInside(dir, abs)
				names = append([]string{rel}, names...)
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
		if at, ok := relInside(realPath(cwd), outer); ok && outer != "" {
			names = append([]string{filepath.Join(at, names[0])}, names...)
			whole = filepath.ToSlash(filepath.Join(at, "\x00"))
		}
	} else if root, ok := fileWorktree(cwd, abs); ok {
		if rel, ok := relInside(root, abs); ok {
			names = []string{rel}
		}
	}
	for i := range names {
		names[i] = filepath.ToSlash(names[i])
	}
	return names, whole
}

// relInside is path relative to dir; ok is false when dir does not hold it. A name may start with two dots.
func relInside(dir, path string) (rel string, ok bool) {
	rel, err := filepath.Rel(dir, path)
	return rel, err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// fileWorktree returns the root of the worktree holding abs when it belongs to the same repository as
// cwd (the same git common dir), so a writer's surfaces hold in the main checkout and every linked
// worktree; a file in a submodule or nested repository is held through the nearest enclosing worktree that
// shares cwd's common dir; a path git places in no worktree (inside .git) falls back to cwd's root. ok is
// false for another repository or clone, and for cwd outside git.
func fileWorktree(cwd, abs string) (string, bool) {
	common, err := commonDir(cwd)
	if err != nil {
		return "", false
	}
	dir := filepath.Dir(abs)
	for {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			break
		}
		if filepath.Dir(dir) == dir {
			return "", false
		}
		dir = filepath.Dir(dir)
	}
	out, err := gitOutput(dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir")
	for err == nil {
		top, fileCommon, _ := strings.Cut(out, "\n")
		if resolved, err := filepath.EvalSymlinks(fileCommon); err == nil {
			fileCommon = resolved
		}
		if fileCommon == common {
			return resolveMissing(top), true
		}
		if filepath.Dir(top) == top {
			return "", false
		}
		if out, err = gitOutput(filepath.Dir(top), "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir"); err != nil {
			return "", false
		}
	}
	top, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false
	}
	return resolveMissing(top), true
}

// surfacesPrompt returns, from a writer's transcript, the text of its first user entry (the launch prompt)
// or, when the parent later sent the writer a message holding an edit-surfaces section, the last such
// message: a grant re-sends the whole section. Parent messages are user entries whose origin kind is
// coordinator; tool results and other user entries never change the surfaces.
func surfacesPrompt(transcript string) (string, bool) {
	f, err := os.Open(transcript)
	if err != nil {
		return "", false
	}
	defer f.Close()
	r := bufio.NewReader(f)
	prompt, found := "", false
	for {
		line, err := r.ReadBytes('\n')
		var e struct {
			Type   string `json:"type"`
			Origin struct {
				Kind string `json:"kind"`
			} `json:"origin"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &e) == nil && e.Type == "user" && (!found || e.Origin.Kind == "coordinator") {
			text, ok := userText(e.Message.Content)
			if !found {
				if !ok {
					return "", false
				}
				prompt, found = text, true
			} else if _, has := surfacesSection(text); ok && has {
				prompt = text
			}
		}
		if err != nil {
			return prompt, found
		}
	}
}

// userText returns a user entry's text: the content string, or its text blocks joined by newlines.
func userText(content json.RawMessage) (string, bool) {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text, true
	}
	var blocks []struct{ Type, Text string }
	if json.Unmarshal(content, &blocks) != nil {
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
