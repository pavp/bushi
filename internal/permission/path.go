package permission

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
)

// Dirs are the directories path rules start from: the session's, the user's home and the one that holds the
// rules file.
type Dirs struct{ Cwd, Home, Rules string }

// DeniedFile returns the first of rules that refuses tool on path. Edit and Write answer to Edit and Read
// rules, and every other tool to Read rules; a path rule named after another tool matches nothing.
func DeniedFile(rules []string, tool, path string, dirs Dirs) (rule string, denied bool) {
	if rule, denied := DeniedTool(rules, tool); denied {
		return rule, true
	}
	path = absolute(expandHome(path, dirs.Home), dirs.Cwd)
	if tool == "Edit" || tool == "Write" {
		if rule, denied := deniedPath(compileRules(rules, "Edit", dirs), path); denied {
			return rule, true
		}
	}
	return deniedPath(compileRules(rules, "Read", dirs), path)
}

// DeniedTool returns the first of rules that refuses every use of tool. mcp__server names all its tools.
func DeniedTool(rules []string, tool string) (rule string, denied bool) {
	for _, rule := range rules {
		name, specifier, ok := splitRule(rule)
		mcp := strings.HasPrefix(name, "mcp__")
		if !ok || specifier != "" && (specifier != "*" || mcp) {
			continue
		}
		if regexp.MustCompile("^"+wildcard(name)+"$").MatchString(tool) || mcp && strings.HasPrefix(tool, name+"__") {
			return rule, true
		}
	}
	return "", false
}

// DeniedURL returns the first of rules that refuses a fetch of address.
func DeniedURL(rules []string, address string) (rule string, denied bool) {
	if rule, denied := DeniedTool(rules, "WebFetch"); denied {
		return rule, true
	}
	// Browsers and Node read a backslash as a slash, so the host ends there.
	address = strings.ReplaceAll(strings.TrimSpace(address), `\`, "/")
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	host := ""
	if u, err := url.Parse(address); err == nil {
		host = domain(u.Hostname())
	}
	for _, rule := range rules {
		name, specifier, _ := splitRule(rule)
		pattern, ok := strings.CutPrefix(specifier, "domain:")
		if name == "WebFetch" && ok && domainPattern(domain(pattern)).MatchString(host) {
			return rule, true
		}
	}
	return "", false
}

func domain(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}

// domainPattern lets * cross a dot only alone or as a leading "*.".
func domainPattern(pattern string) *regexp.Regexp {
	if pattern == "*" {
		return regexp.MustCompile("")
	}
	prefix := ""
	if rest, ok := strings.CutPrefix(pattern, "*."); ok {
		prefix, pattern = `.+\.`, rest
	}
	return regexp.MustCompile("^" + prefix + strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, "[^.]*") + "$")
}

// pathRule is a rule's path as a gitignore pattern under base.
type pathRule struct {
	rule, base string
	pattern    *regexp.Regexp
	// carvable rules start from the working directory; only those yield to a later negated one.
	carvable, negated bool
}

// compileRules reads the path rules of kind, Read or Edit.
func compileRules(rules []string, kind string, dirs Dirs) []pathRule {
	var compiled []pathRule
	for _, rule := range rules {
		if name, specifier, ok := splitRule(rule); ok && name == kind && specifier != "" {
			compiled = append(compiled, pathRules(rule, specifier, dirs)...)
		}
	}
	return compiled
}

// deniedPath returns the rule that matches the absolute path or the file it leads to.
func deniedPath(rules []pathRule, path string) (string, bool) {
	for _, p := range []string{filepath.Clean(path), realPath(path)} {
		if rule := blockedBy(rules, p); rule != "" {
			return rule, true
		}
	}
	return "", false
}

// absolute keeps a link followed by "..", which filepath.Join would drop.
func absolute(path, dir string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return dir + "/" + path
}

// blockedBy reads rules as git reads a .gitignore: from the top directory down to path, the last rule that
// matches decides, and nothing reopens what is inside a blocked directory.
func blockedBy(rules []pathRule, path string) string {
	for i := 1; i <= len(path); i++ {
		if i < len(path) && path[i] != '/' {
			continue
		}
		blocked := ""
		for _, r := range rules {
			rel, ok := strings.CutPrefix(path[:i]+"/", strings.TrimSuffix(r.base, "/")+"/")
			// Only ** covers the base itself.
			if !ok || rel == "" && r.pattern.String() != everything || !r.pattern.MatchString(strings.TrimSuffix(rel, "/")) {
				continue
			}
			switch {
			case r.negated:
				blocked = ""
			case !r.carvable:
				return r.rule
			default:
				blocked = r.rule
			}
		}
		if blocked != "" {
			return blocked
		}
	}
	return ""
}

// pathRules reads a rule's path from the directory its first characters name: // the filesystem root, ~/ the
// home, / the rules file's directory, anything else the working directory. A base reached through a symlink
// gives a second rule at its real place.
func pathRules(rule, specifier string, dirs Dirs) []pathRule {
	r := pathRule{rule: rule}
	specifier, r.negated = strings.CutPrefix(specifier, "!")
	pattern := strings.TrimSuffix(specifier, "/")
	switch {
	case r.negated:
		r.base, r.carvable = dirs.Cwd, true
		pattern = strings.TrimPrefix(pattern, "./")
	case strings.HasPrefix(pattern, "//"):
		r.base, pattern = "/", pattern[2:]
	case strings.HasPrefix(pattern, "~/"):
		r.base, pattern = dirs.Home, pattern[2:]
	case strings.HasPrefix(pattern, "/"):
		r.base, pattern = dirs.Rules, pattern[1:]
	default:
		r.base, r.carvable = dirs.Cwd, true
		pattern = strings.TrimPrefix(pattern, "./")
	}
	if r.carvable {
		// A bare name, or one directory before /**, matches at any depth.
		if first, rest, _ := strings.Cut(pattern, "/"); first != "**" && (rest == "" || rest == "**") {
			pattern = "**/" + pattern
		}
		pattern = strings.TrimPrefix(pattern, "/")
	} else {
		for {
			first, rest, ok := strings.Cut(pattern, "/")
			if !ok || strings.ContainsAny(first, `*?[\`) {
				break
			}
			r.base, pattern = filepath.Join(r.base, first), rest
		}
	}
	r.pattern = gitignore(pattern)
	real := r
	real.base = realPath(r.base)
	if real.base == r.base {
		return []pathRule{r}
	}
	return []pathRule{r, real}
}

const everything = "(?is)^.*$"

// gitignore compiles a pattern anchored at its base. Case never matters, as on macOS disks.
func gitignore(pattern string) *regexp.Regexp {
	var out strings.Builder
	segments := strings.Split(pattern, "/")
	for i, segment := range segments {
		last := i == len(segments)-1
		switch {
		case segment == "**" && !last:
			out.WriteString("(?:.*/)?")
		case segment == "**" && i == 0:
			out.WriteString(".*")
		case segment == "**":
			// The directory itself counts, so listing or searching it is refused too.
			out.WriteString("(?:/.*)?")
		default:
			out.WriteString(segmentPattern(segment))
			if !last && !(segments[i+1] == "**" && i+2 == len(segments)) {
				out.WriteString("/")
			}
		}
	}
	compiled, err := regexp.Compile("(?is)^" + out.String() + "$")
	if err != nil {
		return regexp.MustCompile("(?is)^" + regexp.QuoteMeta(pattern) + "$")
	}
	return compiled
}

var segmentToken = regexp.MustCompile(`(?s)\*+|\?|\[[!^]?\]?[^\]]*\]|\\.|.`)

func segmentPattern(segment string) string {
	return segmentToken.ReplaceAllStringFunc(segment, func(token string) string {
		switch {
		case token[0] == '*':
			return "[^/]*"
		case token == "?":
			return "[^/]"
		case token[0] == '[' && len(token) > 1:
			if token[1] == '!' {
				return "[^" + token[2:]
			}
			return token
		case token[0] == '\\' && len(token) > 1:
			return regexp.QuoteMeta(token[1:])
		}
		return regexp.QuoteMeta(token)
	})
}

func expandHome(path, home string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		return home + path[1:]
	}
	return path
}

// realPath is the file path leads to, through links to files and in directories that do not exist yet.
func realPath(path string) string {
	if target, err := atomicfile.Target(path); err == nil {
		path = target
	}
	path = filepath.Clean(path)
	exists := 0
	for i := 1; i <= len(path); i++ {
		if i < len(path) && path[i] != '/' {
			continue
		}
		if _, err := os.Stat(path[:i]); err != nil {
			break
		}
		exists = i
	}
	real, err := filepath.EvalSymlinks(path[:exists])
	if err != nil {
		return path
	}
	return filepath.Join(real, path[exists:])
}

// fileUse is a file a script reads or writes, after how many of its commands.
type fileUse struct {
	path  string
	write bool
	after int
}

// deniedFiles returns the first of rules that refuses a file a script names: the operands of the commands
// Claude Code reads them from, and redirections. A relative path is tried from the session's directory and from
// the one the last cd moved to, since a cd in a subshell or a failed one leaves the first.
func deniedFiles(rules []string, commands [][]string, redirects []fileUse, dirs Dirs) (rule string, denied bool) {
	reads, edits := compileRules(rules, "Read", dirs), compileRules(rules, "Edit", dirs)
	vars := map[string]string{"HOME": dirs.Home}
	expand := func(text string) string {
		return expandHome(os.Expand(text, func(name string) string { return vars[name] }), dirs.Home)
	}
	cwd := dirs.Cwd
	checked := map[fileUse]bool{}
	check := func(use fileUse) (string, bool) {
		path := expand(use.path)
		if path == "" {
			return "", false
		}
		compiled := reads
		if use.write {
			compiled = edits
		}
		for _, dir := range []string{dirs.Cwd, cwd} {
			file := fileUse{path: absolute(path, dir), write: use.write}
			if checked[file] {
				continue
			}
			checked[file] = true
			if rule, denied := deniedPath(compiled, file.path); denied {
				return rule, true
			}
		}
		return "", false
	}
	for i := 0; i <= len(commands); i++ {
		var uses []fileUse
		for len(redirects) > 0 && (redirects[0].after <= i || i == len(commands)) {
			uses, redirects = append(uses, redirects[0]), redirects[1:]
		}
		if i < len(commands) {
			words := commands[i]
			for rest := words; len(rest) > 0; rest = unwrap(rest) {
				words = rest
				if name, value, _ := strings.Cut(words[0], "="); assignment.MatchString(words[0]) {
					vars[name] = expand(unquote(value))
				}
			}
			if words[0] == "cd" && len(words) > 1 {
				cwd = filepath.Clean(absolute(expand(words[len(words)-1]), cwd))
			}
			uses = append(uses, operands(words[0], words[1:])...)
		}
		for _, use := range uses {
			if rule, denied := check(use); denied {
				return rule, true
			}
		}
	}
	return "", false
}

// fileCommands says what the operands of each command are.
var fileCommands = map[string]string{
	"cat": "read", "head": "read", "tail": "read", "nl": "read", "wc": "read", "sort": "read", "uniq": "read", "cut": "read",
	"strings": "read", "od": "read", "base64": "read", "tac": "read", "rev": "read", "fold": "read", "column": "read", "paste": "read",
	"comm": "read", "diff": "read", "cmp": "read", "stat": "read", "file": "read", "ls": "read",
	"grep": "script", "egrep": "script", "fgrep": "script", "rg": "script", "sed": "script", "awk": "script", "jq": "script",
	"find": "find", "cp": "copy",
	"tee": "write", "touch": "write", "mkdir": "write", "rm": "write", "rmdir": "write", "mv": "write",
}

var (
	scriptOption = regexp.MustCompile(`^(-[A-Za-z]*[ef]|--(file|regexp|expression|from-file)(=.*)?)$`)
	inPlace      = regexp.MustCompile(`^(-[A-Za-z]*i|--in-place)`)
)

func operands(name string, args []string) []fileUse {
	use := fileCommands[name]
	if use == "" {
		return nil
	}
	var files []fileUse
	options, script, edits := true, use == "script", false
	for _, arg := range args {
		if options && len(arg) > 1 && arg[0] == '-' {
			if use == "find" && len(files) > 0 {
				break
			}
			options = arg != "--"
			script = script && !scriptOption.MatchString(arg)
			edits = edits || name == "sed" && inPlace.MatchString(arg)
			continue
		}
		// The first operand is the pattern or program, unless an option gave it.
		if script {
			script = false
			continue
		}
		files = append(files, fileUse{path: arg, write: use == "write"})
	}
	if use == "copy" && len(files) > 0 {
		files[len(files)-1].write = true
	}
	if edits {
		for _, f := range files {
			files = append(files, fileUse{path: f.path, write: true})
		}
	}
	return files
}
