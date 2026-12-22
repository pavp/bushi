package permission

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Dirs are the directories path rules start from: the session's, the user's home and the one that holds the
// rules file. Agent is Pi's own, whose files are protected.
type Dirs struct {
	Cwd, Home, Rules, Agent string
	// AcceptEdits lets files in Cwd change without a rule.
	AcceptEdits bool
}

// DeniedFile returns the first of rules that refuses tool on path. Edit and Write answer to Edit and Read
// rules, and every other tool to Read rules; a path rule named after another tool matches nothing.
func DeniedFile(rules []string, tool, path string, dirs Dirs) (rule string, denied bool) {
	if rule, denied := DeniedTool(rules, tool); denied {
		return rule, true
	}
	path = absolute(expandHome(path, dirs.Home), dirs.Cwd)
	if tool == "Edit" || tool == "Write" {
		if rule, denied := deniedPath(compileRules(rules, "Edit", dirs, false), path); denied {
			return rule, true
		}
	}
	return deniedPath(compileRules(rules, "Read", dirs, false), path)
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
	host := hostOf(address)
	for _, rule := range rules {
		name, specifier, _ := splitRule(rule)
		pattern, ok := strings.CutPrefix(specifier, "domain:")
		if name == "WebFetch" && ok && domainPattern(domain(pattern)).MatchString(host) {
			return rule, true
		}
	}
	return "", false
}

// AllowedTool reports whether a rule allows every use of tool. A wildcard counts only after mcp__server__, and
// mcp__server covers no tool whose server could be a longer name.
func AllowedTool(rules []string, tool string) bool {
	return slices.ContainsFunc(rules, func(rule string) bool {
		rule = strings.TrimSpace(rule)
		name, specifier, ok := splitRule(rule)
		server, mcp := strings.CutPrefix(name, "mcp__")
		if !ok || !mcp {
			return ok && name == tool && (rule == name || specifier == "*" && fileKinds[tool] == "")
		}
		server, _, one := strings.Cut(server, "__")
		if rest, ok := strings.CutPrefix(tool, name+"__"); !one {
			return ok && rule == name && !strings.HasPrefix(rest, "_") && !strings.Contains(rest, "__")
		}
		return rule == name && server != "" && !strings.Contains(server, "*") && regexp.MustCompile("^"+wildcard(name)+"$").MatchString(tool)
	})
}

// fileKinds are the file tools, with the rules whose paths they answer to.
var fileKinds = map[string]string{"Read": "Read", "Grep": "Read", "Glob": "Read", "LS": "Read", "Edit": "Edit", "Write": "Edit"}

// AllowedFile reports whether a rule allows tool, one of fileKinds, on path. Where DeniedFile errs towards matching,
// it errs towards asking: the path as written and the file it leads to must both match, with the same case, and no rule allows a write to
// a protected path.
func AllowedFile(rules []string, tool, path string, dirs Dirs) bool {
	kind := fileKinds[tool]
	if kind == "Edit" && Protected(path, dirs) {
		return false
	}
	if AllowedTool(rules, tool) || kind == "Read" && AllowedTool(rules, kind) || kind == "Edit" && dirs.AcceptEdits && InWorkingDir(path, dirs) {
		return true
	}
	if slices.Contains(rules, tool+"(*)") {
		rules = append(slices.Clone(rules), kind+"(*)")
	}
	compiled := compileRules(rules, kind, dirs, true)
	path = absolute(expandHome(path, dirs.Home), dirs.Cwd)
	for _, p := range spellings(path) {
		if blockedBy(compiled, p) == "" {
			return false
		}
	}
	return true
}

var plainHost = regexp.MustCompile("^[A-Za-z0-9.-]+$")

// AllowedURL reports whether a rule allows a fetch of address. An address that programs may read in two ways
// matches no domain.
func AllowedURL(rules []string, address string) bool {
	if AllowedTool(rules, "WebFetch") {
		return true
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.User != nil || strings.Contains(address, `\`) || !plainHost.MatchString(u.Hostname()) {
		return false
	}
	return slices.ContainsFunc(rules, func(rule string) bool {
		name, specifier, _ := splitRule(rule)
		pattern, ok := strings.CutPrefix(specifier, "domain:")
		return name == "WebFetch" && ok && domainPattern(domain(pattern)).MatchString(domain(u.Hostname()))
	})
}

var urlScheme = regexp.MustCompile("(?i)^(https?:|[a-z][a-z0-9+.-]*://)")

// hostOf reads the host as browsers and Node do, also from addresses net/url refuses: they drop tabs and line
// breaks, take a backslash for a slash and need no slash after https:.
func hostOf(address string) string {
	address = strings.NewReplacer("\t", "", "\n", "", "\r", "", `\`, "/").Replace(strings.TrimSpace(address))
	host := strings.TrimLeft(urlScheme.ReplaceAllString(address, ""), "/")
	if end := strings.IndexAny(host, "/?#"); end >= 0 {
		host = host[:end]
	}
	host = host[strings.LastIndex(host, "@")+1:]
	if decoded, err := url.PathUnescape(host); err == nil {
		host = decoded
	}
	return domain(regexp.MustCompile(":[0-9]*$").ReplaceAllString(host, ""))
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

// compileRules reads the path rules of kind, Read or Edit. Read as allow rules they match less: only the case
// written, src/** only at the working directory, no negation, and a link in the rule is not followed, since what it
// leads to can change.
func compileRules(rules []string, kind string, dirs Dirs, allow bool) []pathRule {
	var compiled []pathRule
	for _, rule := range rules {
		if name, specifier, ok := splitRule(rule); ok && name == kind && specifier != "" {
			compiled = append(compiled, pathRules(rule, specifier, dirs, allow)...)
		}
	}
	return compiled
}

// deniedPath returns the rule that matches the absolute path or the file it leads to.
func deniedPath(rules []pathRule, path string) (string, bool) {
	for _, p := range []string{filepath.Clean(path), realPath(path)} {
		// The rules are in lower case too.
		p = strings.ToLower(p)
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
			if !ok || rel == "" && !strings.HasSuffix(r.pattern.String(), everything) || !r.pattern.MatchString(strings.TrimSuffix(rel, "/")) {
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
func pathRules(rule, specifier string, dirs Dirs, allow bool) []pathRule {
	r := pathRule{rule: rule}
	specifier, r.negated = strings.CutPrefix(specifier, "!")
	if allow && r.negated {
		return nil
	}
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
		if first, rest, _ := strings.Cut(pattern, "/"); first != "**" && (rest == "" || rest == "**" && !allow) {
			pattern = "**/" + pattern
		}
		pattern = strings.TrimPrefix(pattern, "/")
	} else {
		for !allow {
			first, rest, ok := strings.Cut(pattern, "/")
			if !ok || strings.ContainsAny(first, `*?[\`) {
				break
			}
			r.base, pattern = filepath.Join(r.base, first), rest
		}
	}
	if r.pattern = gitignore(pattern, r.negated, allow); r.pattern == nil {
		return nil
	}
	real := r
	real.base = realPath(r.base)
	if !allow {
		r.base, real.base = strings.ToLower(r.base), strings.ToLower(real.base)
	}
	if real.base == r.base {
		return []pathRule{r}
	}
	return []pathRule{r, real}
}

const everything = ")^.*$"

// gitignore compiles a pattern anchored at its base. Case never matters, as on macOS disks, but in an allow rule,
// where a pattern git may read otherwise gives nil.
func gitignore(pattern string, negated, allow bool) *regexp.Regexp {
	flags := "(?is)"
	if allow {
		flags = "(?s)"
	}
	if allow && slices.ContainsFunc(segmentToken.FindAllString(pattern, -1), func(token string) bool {
		return token == `\` || token == `\/` || token[0] == '[' && !plainClass.MatchString(token)
	}) {
		return nil
	}
	var out strings.Builder
	segments := slices.CompactFunc(strings.Split(pattern, "/"), func(a, b string) bool { return a == "**" && b == "**" })
	for i, segment := range segments {
		last := i == len(segments)-1
		switch {
		case segment == "**" && !last:
			out.WriteString("(?:.*/)?")
		case segment == "**" && i == 0:
			out.WriteString(".*")
		case segment == "**" && negated:
			out.WriteString("/.*")
		case segment == "**":
			// The directory itself counts, so listing or searching it is refused too.
			out.WriteString("(?:/.*)?")
		default:
			out.WriteString(segmentPattern(segment, allow))
			if !last && !(segments[i+1] == "**" && i+2 == len(segments)) {
				out.WriteString("/")
			}
		}
	}
	compiled, err := regexp.Compile(flags + "^" + out.String() + "$")
	if err != nil && allow {
		return nil
	}
	if err != nil {
		return regexp.MustCompile("(?is)^" + regexp.QuoteMeta(strings.ToLower(pattern)) + "$")
	}
	return compiled
}

// plainClass is a class that means the same in git and in Go, and holds no slash.
var plainClass = regexp.MustCompile(`^\[[!^]?(?:[A-Za-z0-9]-[A-Za-z0-9]|[A-Za-z0-9_.])+\]$`)

var segmentToken = regexp.MustCompile(`(?s)\*+|\?|\[[!^]?\]?[^\]]*\]|\\.|.`)

// segmentPattern lowers the text of a deny rule as the path is lowered, but not a class: [A-z] would lose the
// characters between the two cases.
func segmentPattern(segment string, allow bool) string {
	fold := strings.ToLower
	if allow {
		fold = strings.Clone
	}
	return segmentToken.ReplaceAllStringFunc(segment, func(token string) string {
		switch {
		case token[0] == '*':
			return "[^/]*"
		case token == "?":
			return "[^/]"
		case token[0] == '[' && len(token) > 1:
			if allow && (token[1] == '!' || token[1] == '^') {
				return "[^/" + token[2:]
			}
			if token[1] == '!' {
				return "[^" + token[2:]
			}
			return token
		case token[0] == '\\' && len(token) > 1:
			return regexp.QuoteMeta(fold(token[1:]))
		}
		return regexp.QuoteMeta(fold(token))
	})
}

func expandHome(path, home string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		return home + path[1:]
	}
	return path
}

const maxLinks = 40

// realPath is the file path leads to, read one name at a time: the target of a link may not exist yet, and ".."
// after a link leaves the directory the link leads to.
func realPath(path string) string {
	real, links := "/", 0
	names := strings.Split(path, "/")
	for len(names) > 0 {
		name := names[0]
		names = names[1:]
		next := filepath.Join(real, name)
		link, err := os.Readlink(next)
		if name == "" || name == "." || name == ".." || err != nil {
			real = next
			continue
		}
		if links++; links > maxLinks {
			return filepath.Clean(path)
		}
		if filepath.IsAbs(link) {
			real = "/"
		}
		names = append(strings.Split(link, "/"), names...)
	}
	return real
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
	reads, edits := compileRules(rules, "Read", dirs, false), compileRules(rules, "Edit", dirs, false)
	vars := map[string]string{"HOME": dirs.Home, "PWD": dirs.Cwd}
	expand := func(text string) string {
		return expandHome(os.Expand(strings.ReplaceAll(text, "$(pwd)", "$PWD"), func(name string) string { return vars[name] }), dirs.Home)
	}
	assign := func(word string) {
		if name, value, _ := strings.Cut(word, "="); assignment.MatchString(word) {
			vars[name] = expand(unquote(value))
		}
	}
	cwd := dirs.Cwd
	checked := map[fileUse]bool{}
	check := func(use fileUse) (string, bool) {
		compiled := reads
		if use.write {
			compiled = edits
		}
		for _, dir := range []string{dirs.Cwd, cwd} {
			vars["PWD"] = dir
			path := expand(use.path)
			if path == "" {
				continue
			}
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
				assign(words[0])
			}
			switch words[0] {
			case "cd":
				if len(words) > 1 {
					cwd = filepath.Clean(absolute(expand(words[len(words)-1]), cwd))
					vars["PWD"] = cwd
				}
			case "export", "declare", "typeset", "local", "readonly":
				for _, word := range words[1:] {
					assign(word)
				}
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

// scriptOptions are the one-letter options of the commands whose first operand is a pattern or a program: text and
// file give it instead, value takes any other value.
var scriptOptions = map[string]struct{ text, file, value string }{
	"grep": {"e", "f", "ABCDdm"}, "egrep": {"e", "f", "ABCDdm"}, "fgrep": {"e", "f", "ABCDdm"},
	"rg":  {"e", "f", "ABCEMTdgjmrt"},
	"sed": {"e", "f", ""},
	"awk": {"e", "f", "Fv"},
	"jq":  {"", "f", "L"},
}

// longOptions say what the words after an option are, one letter each: s the program itself, f a file that holds
// it, r another file it reads, v any other value. An empty one leaves no program to give.
var longOptions = map[string]string{
	"--regexp": "s", "--expression": "s", "--file": "f", "--from-file": "f", "--files": "",
	"--after-context": "v", "--before-context": "v", "--context": "v", "--max-count": "v", "--include": "v", "--exclude": "v",
	"--exclude-dir": "v", "--glob": "v", "--iglob": "v", "--type": "v", "--type-not": "v",
	"--arg": "vv", "--argjson": "vv", "--slurpfile": "vr", "--rawfile": "vr", "--indent": "v",
}

func operands(name string, args []string) []fileUse {
	use := fileCommands[name]
	if use == "" {
		return nil
	}
	if use == "script" {
		return scriptOperands(name, args)
	}
	var files []fileUse
	options := true
	for _, arg := range args {
		if options && len(arg) > 1 && arg[0] == '-' {
			if use == "find" && len(files) > 0 {
				break
			}
			options = arg != "--"
			continue
		}
		files = append(files, fileUse{path: arg, write: use == "write"})
	}
	if use == "copy" && len(files) > 0 {
		files[len(files)-1].write = true
	}
	return files
}

func scriptOperands(name string, args []string) (files []fileUse) {
	script, edits := true, false
	var programs []fileUse
	// sed -i, wherever it stands, reads and writes every operand, but only reads its program.
	defer func() {
		if edits {
			for _, f := range slices.Clone(files) {
				files = append(files, fileUse{path: f.path, write: true})
			}
		}
		files = append(files, programs...)
	}()
	next := ""
	for i, arg := range args {
		if next != "" {
			if next[0] == 'f' || next[0] == 'r' {
				programs = append(programs, fileUse{path: arg})
			}
			next = next[1:]
			continue
		}
		switch {
		case arg == "--":
			for _, rest := range args[i+1:] {
				if !script {
					files = append(files, fileUse{path: rest})
				}
				script = false
			}
			return files
		case strings.HasPrefix(arg, "--"):
			option, value, attached := strings.Cut(arg, "=")
			kind, known := longOptions[option]
			if known && (kind == "" || kind == "s" || kind == "f") {
				script = false
			}
			if attached && kind == "f" {
				programs = append(programs, fileUse{path: value})
			} else if !attached {
				next = kind
			}
			edits = edits || name == "sed" && option == "--in-place"
		case len(arg) > 1 && arg[0] == '-':
			letters := scriptOptions[name]
		cluster:
			for j, letter := range arg[1:] {
				value := arg[1+j+len(string(letter)):]
				kind := ""
				switch {
				case name == "sed" && letter == 'i':
					// What follows is the suffix of the backup.
					edits = true
					break cluster
				case strings.ContainsRune(letters.text, letter):
					kind, script = "s", false
				case strings.ContainsRune(letters.file, letter):
					kind, script = "f", false
				case strings.ContainsRune(letters.value, letter):
					kind = "v"
				default:
					continue
				}
				if value == "" {
					next = kind
				} else if kind == "f" {
					programs = append(programs, fileUse{path: value})
				}
				break
			}
		case script:
			script = false
		default:
			files = append(files, fileUse{path: arg})
		}
	}
	return files
}
