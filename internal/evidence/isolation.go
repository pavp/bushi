// Package evidence reads what verification runs left behind.
package evidence

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/pavp/bushi/internal/risk"
)

// Leak is one tool call of a walk that read the implementation, its tests or a diff.
type Leak struct {
	Kind   string // source, test or diff
	Target string
	Tool   string
	Call   int
}

// Report is what a walk's transcript shows about its isolation.
type Report struct {
	Calls int
	Leaks []Leak
}

func (r Report) Isolated() bool { return len(r.Leaks) == 0 }

var (
	diffCommand = regexp.MustCompile(`\bgit\s+(?:-C\s+\S+\s+)?(?:diff|show)\b|\bgit\s+(?:-C\s+\S+\s+)?log\b[^\n]*\s-p\b|\bdiff\s+(?:-\w*r\w*|--recursive)\b`)
	reader      = regexp.MustCompile(`\b(?:cat|sed|head|tail|less|more|rg|grep|awk|nl|bat)\b`)
	testPath    = regexp.MustCompile(`(?:_test\.|\.test\.|\.spec\.)|(?:^|/)(?:tests?|__tests__)/`)
)

// Isolation scans a walk's JSONL transcript for reads of files repo tracks (Markdown docs aside, text an
// agent follows included), searches inside repo, and diffs. It is a heuristic over the recorded tool
// inputs: it reports, it never proves a walk blind.
func Isolation(transcript, repo string) (Report, error) {
	root, err := gitOut(repo, "rev-parse", "--show-toplevel")
	if err != nil {
		return Report{}, fmt.Errorf("%s is not in a git repository", repo)
	}
	files, err := gitOut(root, "ls-files")
	if err != nil {
		return Report{}, err
	}
	var code []string
	for _, f := range strings.Split(files, "\n") {
		if f != "" && (!strings.HasSuffix(f, ".md") || risk.IsInstructionText(f)) {
			code = append(code, f)
		}
	}
	sort.Slice(code, func(i, j int) bool { return len(code[i]) > len(code[j]) })
	roots := []string{root}
	if abs, err := filepath.Abs(repo); err == nil && abs != root {
		roots = append(roots, abs)
	}
	f, err := os.Open(transcript)
	if err != nil {
		return Report{}, err
	}
	defer f.Close()
	var r Report
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var entry struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &entry) != nil {
			continue
		}
		var parts []struct {
			Type  string         `json:"type"`
			Name  string         `json:"name"`
			Input map[string]any `json:"input"`
		}
		if json.Unmarshal(entry.Message.Content, &parts) != nil {
			continue
		}
		for _, p := range parts {
			if p.Type != "tool_use" {
				continue
			}
			r.Calls++
			if l, ok := leakOf(p.Name, p.Input, roots, code); ok {
				l.Tool, l.Call = p.Name, r.Calls
				r.Leaks = append(r.Leaks, l)
			}
		}
	}
	return r, sc.Err()
}

func leakOf(tool string, input map[string]any, roots []string, code []string) (Leak, bool) {
	str := func(k string) string { s, _ := input[k].(string); return s }
	switch tool {
	case "Read":
		rel, ok := inside(roots, str("file_path"))
		if ok && contains(code, rel) {
			return Leak{Kind: kindOf(rel), Target: rel}, true
		}
	case "Grep":
		if rel, ok := inside(roots, str("path")); ok {
			return Leak{Kind: "source", Target: rel}, true
		}
	case "Bash", "REPL":
		text := str("command") + str("code")
		if m := diffCommand.FindString(text); m != "" {
			return Leak{Kind: "diff", Target: lineOf(text, m)}, true
		}
		if reader.MatchString(text) {
			for _, c := range code {
				if strings.Contains(text, c) {
					return Leak{Kind: kindOf(c), Target: c}, true
				}
			}
		}
	}
	return Leak{}, false
}

// inside returns p relative to the repository when p is its root or below it; roots holds the root as git
// prints it and as the caller spelled it, since a symlinked temp directory gives two spellings.
func inside(roots []string, p string) (string, bool) {
	if p == "" || !filepath.IsAbs(p) {
		return "", false
	}
	for _, root := range roots {
		if rel, err := filepath.Rel(root, p); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			return filepath.ToSlash(rel), true
		}
	}
	return "", false
}

func kindOf(path string) string {
	if testPath.MatchString(path) {
		return "test"
	}
	return "source"
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func lineOf(text, match string) string {
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, match) {
			l = strings.TrimSpace(l)
			if len(l) > 80 {
				l = l[:80] + "..."
			}
			return l
		}
	}
	return match
}

func gitOut(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}
