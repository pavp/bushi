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
	// gitOpts matches the global options git takes before its subcommand, such as -C <dir>, -P or --no-pager.
	gitOpts     = `\bgit(?:\s+(?:-[Cc]\s+\S+|-\S+))*\s+`
	diffCommand = regexp.MustCompile(gitOpts + `(?:diff|show)\b|` + gitOpts + `log\b[^\n]*\s(?:-p|--patch)\b|\bdiff(?:\s+-\S+)*\s+(?:-\w*r\w*|--recursive)\b`)
	reader      = regexp.MustCompile(`\b(?:cat|sed|head|tail|less|more|rg|grep|awk|nl|bat)\b`)
	searcher    = regexp.MustCompile(`^(?:rg|grep|egrep|fgrep|ag|ack|find)$`)
	separator   = regexp.MustCompile("[|;&\n`()]+")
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
	dirs := map[string]bool{}
	for _, f := range strings.Split(files, "\n") {
		if f == "" || strings.HasSuffix(f, ".md") && !risk.IsInstructionText(f) {
			continue
		}
		code = append(code, f)
		for d := filepath.Dir(f); d != "."; d = filepath.Dir(d) {
			dirs[d] = true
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
			Cwd     string `json:"cwd"`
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
			if l, ok := leakOf(p.Name, p.Input, entry.Cwd, roots, code, dirs); ok {
				l.Tool, l.Call = p.Name, r.Calls
				r.Leaks = append(r.Leaks, l)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return Report{}, err
	}
	if r.Calls == 0 {
		return Report{}, fmt.Errorf("%s is not a transcript: it records no tool call", transcript)
	}
	return r, nil
}

func leakOf(tool string, input map[string]any, cwd string, roots, code []string, dirs map[string]bool) (Leak, bool) {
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
		if dir := runDir(text, cwd); filepath.IsAbs(dir) && !namesRoot(text, roots) {
			if _, in := inside(roots, dir); !in {
				// It runs elsewhere (a fixture repository) and names no path into this one.
				return Leak{}, false
			}
		}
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
		if rel, ok := searchInside(text, cwd, roots, code, dirs); ok {
			return Leak{Kind: kindOf(rel), Target: rel}, true
		}
	}
	return Leak{}, false
}

// searchInside returns the first path operand of a search command that names the repository, one of
// its tracked folders or one of the files it scans: an absolute path, or a relative one resolved from the
// call's working directory, or, with no working directory recorded, taken from the repository root.
func searchInside(text, cwd string, roots, code []string, dirs map[string]bool) (string, bool) {
	for _, segment := range separator.Split(text, -1) {
		args := strings.Fields(segment)
		if len(args) == 0 || !searcher.MatchString(filepath.Base(args[0])) {
			continue
		}
		// A search's pattern is not a path: the first operand, or the one after -e or -f.
		pattern := filepath.Base(args[0]) != "find"
		for _, a := range args[1:] {
			a = strings.Trim(a, `'"`)
			switch {
			case a == "-e" || a == "-f" || a == "--regexp" || a == "--file":
				pattern = true
				continue
			case a == "" || strings.HasPrefix(a, "-"):
				continue
			case pattern:
				pattern = false
				continue
			}
			rel, ok := filepath.ToSlash(filepath.Clean(a)), cwd != ""
			if filepath.IsAbs(a) || cwd != "" {
				p := a
				if !filepath.IsAbs(p) {
					p = filepath.Join(cwd, p)
				}
				rel, ok = inside(roots, p)
			}
			if (ok && rel == ".") || dirs[rel] || contains(code, rel) {
				return rel, true
			}
		}
	}
	return "", false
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

// runDir returns the directory a command runs in: the last absolute cd or git -C target it names, or the
// call's working directory. A relative or unexpanded target (cd ${X}) is not followed.
func runDir(text, cwd string) string {
	dir := cwd
	for _, segment := range separator.Split(text, -1) {
		args := strings.Fields(segment)
		for i := 0; i+1 < len(args); i++ {
			if (args[i] == "cd" && i == 0) || (args[i] == "-C" && i > 0 && args[0] == "git") {
				if a := strings.Trim(args[i+1], `'"`); filepath.IsAbs(a) {
					dir = a
				}
			}
		}
	}
	return dir
}

// namesRoot reports whether a command spells out a path into the repository.
func namesRoot(text string, roots []string) bool {
	for _, root := range roots {
		if strings.Contains(text, root) {
			return true
		}
	}
	return false
}
