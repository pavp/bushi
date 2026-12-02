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
	// commandOut matches the REPL calls that hand the shell or files text outside a $ template; .cwd and
	// .env only change where a template runs, which elsewhere judges.
	commandOut = regexp.MustCompile(`\b(?:file|Read|Grep|Glob|Bash)\s*\(|\btools\.|\$\s*\(`)
	// declarator matches one const declarator whose value joins string literals and names with +.
	declarator = regexp.MustCompile(`^\s*([A-Za-z_$][\w$]*)\s*=\s*((?:'[^'\\\n]*'|"[^"\\\n]*"|[A-Za-z_$][\w$]*)(?:\s*\+\s*(?:'[^'\\\n]*'|"[^"\\\n]*"|[A-Za-z_$][\w$]*))*)\s*(,|;|\n|$)`)
	declName   = regexp.MustCompile(`^\s*([A-Za-z_$][\w$]*)`)
	constKey   = regexp.MustCompile(`\bconst\s+`)
	otherDecl  = regexp.MustCompile(`\b(?:let|var|function|class)\s+([A-Za-z_$][\w$]*)`)
	term       = regexp.MustCompile(`'([^']*)'|"([^"]*)"|([A-Za-z_$][\w$]*)`)
	ident      = regexp.MustCompile(`^\s*([A-Za-z_$][\w$]*)\s*$`)
	reader     = regexp.MustCompile(`\b(?:cat|sed|head|tail|less|more|rg|grep|awk|nl|bat)\b`)
	expansion  = regexp.MustCompile(`^\$\{([A-Za-z_$][\w$]*)\}|^\$([A-Za-z_]\w*)`)
)

const (
	// pathBoundary holds what can come right before a path the shell hands a reader.
	pathBoundary = " \t\n'\"/=:<>(`$"
	// tokenEnd holds what ends the shell word a path is part of.
	tokenEnd = " \t\n|;&<>()`="
	// unresolved holds what leaves a path to the shell to expand.
	unresolved = "$`~*?[{}"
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
	type call struct {
		name, cwd string
		input     map[string]any
	}
	var calls []call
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
			if p.Type == "tool_use" {
				calls = append(calls, call{p.Name, entry.Cwd, p.Input})
			}
		}
	}
	if err := sc.Err(); err != nil {
		return Report{}, err
	}
	var repl []string
	for _, c := range calls {
		if s, _ := c.input["code"].(string); c.name == "REPL" {
			repl = append(repl, s)
		}
	}
	h.code, h.dirs, h.vals = code, dirs, constants(repl)
	var r Report
	for _, c := range calls {
		r.Calls++
		if l, ok := h.leakOf(c.name, c.input, c.cwd); ok {
			l.Tool, l.Call = c.name, r.Calls
			if dir, ok := h.elsewhere(c.name, c.input, c.cwd); ok {
				r.Outside = append(r.Outside, Leak{Kind: "outside", Target: dir, Tool: c.name, Call: r.Calls})
			} else {
				r.Leaks = append(r.Leaks, l)
			}
		}
	}
	if r.Calls == 0 {
		return Report{}, fmt.Errorf("%s is not a transcript: it records no tool call", transcript)
	}
	return r, nil
}

func (h home) leakOf(tool string, input map[string]any, cwd string) (Leak, bool) {
	str := func(k string) string { s, _ := input[k].(string); return s }
	switch tool {
	case "Read":
		rel, ok := inside(h.roots, str("file_path"))
		if ok && contains(h.code, rel) {
			return Leak{Kind: kindOf(rel), Target: rel}, true
		}
	case "Grep":
		if rel, ok := inside(h.roots, str("path")); ok {
			return Leak{Kind: "source", Target: rel}, true
		}
	case "Bash", "REPL":
		text := str("command")
		if tool == "REPL" {
			text = h.shellText(str("code"))
		}
		if m := diffCommand.FindString(text); m != "" {
			return Leak{Kind: "diff", Target: lineOf(text, m)}, true
		}
		if rel, ok := h.readOf(text); ok {
			return Leak{Kind: kindOf(rel), Target: rel}, true
		}
		if rel, ok := searchInside(text, cwd, h.roots, h.code, h.dirs); ok {
			return Leak{Kind: kindOf(rel), Target: rel}, true
		}
	}
	return Leak{}, false
}

// shellText returns what REPL code hands the shell: its $ templates when it reaches the shell or files only
// through them, so prose in other strings, such as a prompt that names git diff, is not read as a command;
// the whole code otherwise.
func (h home) shellText(code string) string {
	tpls, rest, ok := templates(code, h.vals)
	if !ok || commandOut.MatchString(rest) {
		return code
	}
	return strings.Join(tpls, "\n")
}

// readOf returns the tracked file shell text that holds a reader word reads: any occurrence of a tracked
// path at a path boundary, since quotes, pipes, substitutions and values set elsewhere hide which operand
// a reader gets, except one whose path is a file outside the repository that is not the tracked one.
func (h home) readOf(text string) (string, bool) {
	if !reader.MatchString(text) {
		return "", false
	}
	for _, c := range h.code {
		for i := 0; ; {
			j := strings.Index(text[i:], c)
			if j < 0 {
				break
			}
			at := i + j
			i = at + 1
			if (at == 0 || strings.ContainsRune(pathBoundary, rune(text[at-1]))) && !h.elsewhereCopy(text, at, c) {
				return c, true
			}
		}
	}
	return "", false
}

// elsewhereCopy reports whether the occurrence of tracked path c at index at of text ends a path token
// that names a file outside the repository, its worktrees and its clones, and that is gone or no longer
// holds the tracked content, as a walk's own scratch copy or a stale export would.
func (h home) elsewhereCopy(text string, at int, c string) bool {
	start := strings.LastIndexAny(text[:at], tokenEnd) + 1
	tok := unquote.Replace(text[start:at]) + c
	if m := expansion.FindStringSubmatch(tok); m != nil {
		v, known := h.vals[m[1]+m[2]]
		if !known || m[1]+m[2] == "HOME" {
			return false
		}
		tok = v + tok[len(m[0]):]
	}
	if !filepath.IsAbs(tok) || strings.ContainsAny(tok, unresolved) {
		return false
	}
	prefix := strings.TrimSuffix(tok, c)
	if prefix = strings.TrimRight(prefix, "/"); prefix == "" {
		prefix = "/"
	}
	if h.reaches(tok) || h.reaches(prefix) || h.sameHistory(prefix) {
		return false
	}
	// A file gone since the walk cannot be told apart from one read through a removed link or worktree.
	if _, err := os.Stat(tok); err != nil {
		return false
	}
	copied, err1 := exec.Command("git", "hash-object", "--", tok).Output()
	tracked, err2 := gitOut(h.root, "rev-parse", "HEAD:"+c)
	return err1 == nil && err2 == nil && strings.TrimSpace(string(copied)) != tracked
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
	code   []string
	dirs   map[string]bool
	vals   map[string]string
}

// elsewhere returns the directory a flagged Bash or REPL call ran in when the call is in the one form
// trusted to run outside the repository. For REPL code every $ template is a shell of its own: each one
// that would be a leak alone must be in that form, and the code around them must reach nothing.
func (h home) elsewhere(tool string, input map[string]any, cwd string) (string, bool) {
	text, _ := input["command"].(string)
	if tool == "Bash" {
		return h.startsOutside(text)
	}
	if tool != "REPL" {
		return "", false
	}
	text, _ = input["code"].(string)
	tpls, rest, ok := templates(text, h.vals)
	if !ok || shellOut.MatchString(rest) {
		return "", false
	}
	if _, leak := h.leakOf("Bash", map[string]any{"command": rest}, cwd); leak {
		return "", false
	}
	dir := ""
	for _, t := range tpls {
		if d, ok := h.startsOutside(t); ok {
			if dir == "" {
				dir = d
			}
		} else if _, leak := h.leakOf("Bash", map[string]any{"command": t}, cwd); leak {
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

// constants returns the string value of each const the REPL code of a transcript declares exactly once,
// across all its calls (again with the same value counts once, as a REPL rerun does), as string literals
// and other such constants joined with +; a name also declared with let, var, function or class, or with
// two values, has none.
func constants(codes []string) map[string]string {
	exprs, seen := map[string]string{}, map[string]int{}
	for _, code := range codes {
		for _, m := range otherDecl.FindAllStringSubmatch(code, -1) {
			seen[m[1]] += 2
		}
		for _, at := range constKey.FindAllStringIndex(code, -1) {
			for i := at[1]; ; {
				m := declarator.FindStringSubmatchIndex(code[i:])
				if m == nil {
					if n := declName.FindStringSubmatch(code[i:]); n != nil {
						seen[n[1]] += 2
					}
					break
				}
				name, expr := code[i+m[2]:i+m[3]], code[i+m[4]:i+m[5]]
				if old, ok := exprs[name]; !ok || old != expr {
					seen[name]++
				}
				exprs[name] = expr
				if code[i+m[6]:i+m[7]] != "," {
					break
				}
				i += m[1]
			}
		}
	}
	vals := map[string]string{}
	var value func(name string, depth int) (string, bool)
	value = func(name string, depth int) (string, bool) {
		if v, ok := vals[name]; ok {
			return v, true
		}
		if seen[name] != 1 || depth > 20 {
			return "", false
		}
		var b strings.Builder
		for _, t := range term.FindAllStringSubmatch(exprs[name], -1) {
			if t[3] == "" {
				b.WriteString(t[1] + t[2])
				continue
			}
			v, ok := value(t[3], depth+1)
			if !ok {
				return "", false
			}
			b.WriteString(v)
		}
		vals[name] = b.String()
		return vals[name], true
	}
	for name := range exprs {
		value(name, 0)
	}
	return vals
}

// templates returns the shell text of each $ template of REPL code, every ${NAME} replaced by the value
// vals gives NAME, quoted as $ quotes it, and the code around them. ok is false when a template
// interpolates anything else or does not end.
func templates(code string, vals map[string]string) (tpls []string, rest string, ok bool) {
	literal := func(expr string) (string, bool) {
		m := ident.FindStringSubmatch(expr)
		if m == nil {
			return "", false
		}
		v, ok := vals[m[1]]
		if !ok || strings.Contains(v, "'") {
			return "", false
		}
		return "'" + v + "'", true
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
