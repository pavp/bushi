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
	// Outside holds the calls that would be leaks but start with a cd to a directory that is neither the
	// repository nor shares its history, Target naming that directory. They leave a walk isolated.
	Outside []Leak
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
	// startCd matches a command whose first step is cd to one literal word, followed by &&; wordPart
	// matches the quoted and bare pieces such a word is made of.
	startCd  = regexp.MustCompile(`^cd\s+((?:'[^']*'|"[^"$\x60\\]*"|[^\s'"$\x60\\~*?\[\]{}();&|<>]+)+)\s*&&`)
	wordPart = regexp.MustCompile(`'([^']*)'|"([^"]*)"|([^'"]+)`)
	// moves matches what, after that first step, could change the directory or the repository git reads,
	// or hide a path from the operand check: another cd, a subshell, an expansion, a -C option.
	moves   = regexp.MustCompile(`(?:^|[\s;&|{])(?:cd|pushd|popd)(?:$|[\s;&|}])|[()$~\x60]|\s-C|--(?:git-dir|work-tree|chdir|directory|cwd)\b|\bGIT_(?:DIR|WORK_TREE)\b`)
	unquote = strings.NewReplacer(`\`, "", "'", "", `"`, "")
	operand = regexp.MustCompile(`[\s|;&<>=,:]+`)
	// shellOut matches the REPL calls that reach the shell or files other than through a $ template.
	shellOut = regexp.MustCompile(`\b(?:file|Read|Grep|Glob|Bash)\s*\(|\btools\.|\$\s*\(|\.(?:cwd|env)\s*\(`)
	constLit = regexp.MustCompile(`\bconst\s+([A-Za-z_$][\w$]*)\s*=\s*(?:'([^'\\\n]*)'|"([^"\\\n]*)")\s*(?:;|\n|$)`)
	ident    = regexp.MustCompile(`^\s*([A-Za-z_$][\w$]*)\s*$`)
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
	h := home{root: root, roots: append([]string(nil), roots...)}
	for _, p := range roots {
		if real, err := filepath.EvalSymlinks(p); err == nil && !contains(h.roots, real) {
			h.roots = append(h.roots, real)
		}
	}
	if common, err := gitOut(root, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil {
		h.common, _ = filepath.EvalSymlinks(common)
	}
	firsts, _ := gitOut(root, "rev-list", "--max-parents=0", "HEAD")
	h.firsts = strings.Fields(firsts)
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
				if dir, ok := h.elsewhere(p.Name, p.Input, entry.Cwd, roots, code, dirs); ok {
					r.Outside = append(r.Outside, Leak{Kind: "outside", Target: dir, Tool: p.Name, Call: r.Calls})
				} else {
					r.Leaks = append(r.Leaks, l)
				}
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

// home tells the repository apart from other directories: its root under every spelling, its git common
// directory, which its worktrees share, and its root commits, which its clones share.
type home struct {
	root   string
	roots  []string
	common string
	firsts []string
}

// elsewhere returns the directory a flagged Bash or REPL call ran in when the call is in the one form
// trusted to run outside the repository. For REPL code every $ template is a shell of its own: each one
// that would be a leak alone must be in that form, and the code around them must reach nothing.
func (h home) elsewhere(tool string, input map[string]any, cwd string, roots, code []string, dirs map[string]bool) (string, bool) {
	text, _ := input["command"].(string)
	if tool == "Bash" {
		return h.startsOutside(text)
	}
	if tool != "REPL" {
		return "", false
	}
	text, _ = input["code"].(string)
	tpls, rest, ok := templates(text)
	if !ok || shellOut.MatchString(rest) {
		return "", false
	}
	if _, leak := leakOf("Bash", map[string]any{"command": rest}, cwd, roots, code, dirs); leak {
		return "", false
	}
	dir := ""
	for _, t := range tpls {
		if d, ok := h.startsOutside(t); ok {
			if dir == "" {
				dir = d
			}
		} else if _, leak := leakOf("Bash", map[string]any{"command": t}, cwd, roots, code, dirs); leak {
			return "", false
		}
	}
	return dir, dir != ""
}

// startsOutside returns the directory of a command that starts with cd to a literal absolute path and &&,
// changes directory nowhere after that, runs in a directory that is not the repository, one of its
// worktrees or a clone, and names no operand that resolves into the repository or holds it.
func (h home) startsOutside(command string) (string, bool) {
	command = strings.TrimSpace(command)
	m := startCd.FindStringSubmatchIndex(command)
	if m == nil {
		return "", false
	}
	var dir string
	for _, p := range wordPart.FindAllStringSubmatch(command[m[2]:m[3]], -1) {
		dir += p[1] + p[2] + p[3]
	}
	// A backslash only quotes the character after it, and quotes only join what they hold to the word
	// around them, so dropping both shows a quote-split word such as c''d as the command it runs.
	rest := unquote.Replace(command[m[1]:])
	if !filepath.IsAbs(dir) || moves.MatchString(rest) {
		return "", false
	}
	// A directory gone since the walk cannot be told apart from a removed worktree of the repository.
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || h.reaches(real) || h.sameHistory(real) {
		return "", false
	}
	for _, a := range operand.Split(rest, -1) {
		if a == "" {
			continue
		}
		if !filepath.IsAbs(a) {
			a = filepath.Join(real, a)
		}
		if h.reaches(a) {
			return "", false
		}
	}
	return dir, true
}

// reaches reports whether p, its symlinks resolved when it exists, is in the repository or holds it.
func (h home) reaches(p string) bool {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	p = filepath.Clean(p)
	for _, root := range h.roots {
		if _, in := inside([]string{root}, p); in {
			return true
		}
		if _, in := inside([]string{p}, root); in {
			return true
		}
	}
	return false
}

// sameHistory reports whether dir is in a worktree or a clone of the repository: the same common
// directory, a shared root commit, or a HEAD the repository has (a shallow clone keeps no root).
func (h home) sameHistory(dir string) bool {
	if common, err := gitOut(dir, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil {
		if real, err := filepath.EvalSymlinks(common); err == nil && real == h.common {
			return true
		}
	}
	firsts, _ := gitOut(dir, "rev-list", "--max-parents=0", "HEAD")
	for _, f := range strings.Fields(firsts) {
		if contains(h.firsts, f) {
			return true
		}
	}
	head, err := gitOut(dir, "rev-parse", "--verify", "-q", "HEAD")
	if err != nil {
		return false
	}
	_, err = gitOut(h.root, "cat-file", "-e", head+"^{commit}")
	return err == nil
}

// templates returns the shell text of each $ template of REPL code, every ${NAME} replaced by the value
// of a string-literal const NAME of the same code, quoted as $ quotes it, and the code around them. ok is
// false when a template interpolates anything else or does not end.
func templates(code string) (tpls []string, rest string, ok bool) {
	consts, seen := map[string]string{}, map[string]int{}
	for _, m := range constLit.FindAllStringSubmatch(code, -1) {
		consts[m[1]] = m[2] + m[3]
		seen[m[1]]++
	}
	literal := func(expr string) (string, bool) {
		m := ident.FindStringSubmatch(expr)
		if m == nil || seen[m[1]] != 1 || strings.Contains(consts[m[1]], "'") ||
			regexp.MustCompile(`\b(?:let|var|function|class)\s+`+regexp.QuoteMeta(m[1])+`\b`).MatchString(code) {
			return "", false
		}
		return "'" + consts[m[1]] + "'", true
	}
	var around strings.Builder
	for i := 0; i < len(code); i++ {
		if code[i] != '$' || i+1 == len(code) || code[i+1] != '\x60' || i > 0 && identByte(code[i-1]) {
			around.WriteByte(code[i])
			continue
		}
		var t strings.Builder
		j := i + 2
		for ; j < len(code) && code[j] != '\x60'; j++ {
			switch {
			case code[j] == '\\' && j+1 < len(code):
				j++
				// \` and \$ lose their backslash in a template.
				if code[j] != '\x60' && code[j] != '$' {
					t.WriteByte('\\')
				}
				t.WriteByte(code[j])
			case strings.HasPrefix(code[j:], "${"):
				end := strings.IndexByte(code[j:], '}')
				if end < 0 {
					return nil, "", false
				}
				v, ok := literal(code[j+2 : j+end])
				if !ok {
					return nil, "", false
				}
				t.WriteString(v)
				j += end
			default:
				t.WriteByte(code[j])
			}
		}
		if j == len(code) {
			return nil, "", false
		}
		tpls = append(tpls, t.String())
		around.WriteByte(' ')
		i = j
	}
	return tpls, around.String(), true
}

func identByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
