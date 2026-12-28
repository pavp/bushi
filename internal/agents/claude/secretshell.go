package claude

import (
	"cmp"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// fileCommands are the commands that read or write what is in the files they name. One that only uses a file, such as
// ssh -i or docker --env-file, is not here.
var fileCommands = setOf("cat tac head tail less more bat nl sort uniq cut paste wc diff cmp comm fold column rev split base64 base32 xxd od hexdump strings " +
	"grep egrep fgrep zgrep rg ag sed awk gawk jq yq perl cp mv rm ln install rsync scp tee touch truncate shred dd tar zip gzip gunzip zcat " +
	"curl wget git open code vi vim nano source .")

// patternCommands are those whose first operand is a pattern or a script, not a file.
var patternCommands = setOf("grep egrep fgrep zgrep rg ag sed awk gawk jq yq perl")

// valueOptions are options with a value in the next word that is not a file the command reads or writes.
var valueOptions = map[string]map[string]bool{
	"grep":  setOf("-A -B -C -m -d -D --include --exclude --exclude-dir --max-count --context --after-context --before-context"),
	"rg":    setOf("-A -B -C -m -g -t -T -j -M -r -d --glob --iglob --type --type-not --max-count --threads --max-depth --max-columns --replace --sort --context --after-context --before-context --color --colors --encoding -E"),
	"ag":    setOf("-A -B -C -m -G --ignore --ignore-dir"),
	"awk":   setOf("-F -v"),
	"gawk":  setOf("-F -v"),
	"jq":    setOf("--indent"),
	"yq":    setOf("-o -p -I --output-format --input-format --indent"),
	"rsync": setOf("-e -f --rsh --filter --exclude --include"),
	"scp":   setOf("-i -F -o -P -J -l -c -S -D"),
	"diff":  setOf("-x -I -L -U -C --exclude --label"),
	"tar":   setOf("--exclude"),
	// curl and wget name files only in these.
	"curl": setOf("-T -o -K --upload-file --output --config"),
	"wget": setOf("-O -i --output-document --input-file --post-file --body-file"),
}

// fileOptions are long options whose value after = is a file, whatever the command.
var fileOptions = setOf("--file --from-file --files-from --target-directory")

// sentFile is the file a curl option such as -d @file or -F name=@file;type=text/plain sends.
var sentFile = regexp.MustCompile(`(?:^|=|^-[dF])[@<]([^;]+)`)

// namedSentFile are the curl options that send a file as name@file, where an = before the @ makes it plain text.
var namedSentFile = setOf("--data-urlencode --url-query --variable")

// curlValues are curl's short options that take the rest of their word, or else the next one, as their value.
const curlValues = "AbcCdDeEFHKmoPQrtTuUwxXyYz"

// runners are the commands that run a command among their own words.
var runners = setOf("sudo doas xargs timeout nice nohup exec stdbuf env command builtin time")

func setOf(words string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(words) {
		set[w] = true
	}
	return set
}

// secretShellProblems returns a problem for each secret file a shell command names to read or write it, and for each
// deletion of the whole home or disk. A script that opens a file itself, or a search that comes across one, is not
// seen, so this is a tripwire, not a boundary.
func secretShellProblems(command, cwd string) (out []problem) {
	home, _ := os.UserHomeDir()
	s := &shellReader{secret: secretFiles(cwd), home: home, seen: map[string]bool{}}
	// The other guards still judge a command the parser panics on.
	defer func() {
		_ = recover()
		out = s.out
	}()
	s.script(command, &shellPlace{dir: cwd, home: home, vars: map[string]string{}})
	return nil
}

type shellReader struct {
	secret func(path string) bool
	home   string
	seen   map[string]bool
	out    []problem
	// commands counts what was read, since loops and eval can repeat without end.
	commands int
}

// readLimit is how many commands, and how many files, are judged: a hook that outlives its time judges nothing.
const readLimit = 5000

// shellPlace is what a command's words depend on: the directory and the variables set before it.
type shellPlace struct {
	dir, home string
	vars      map[string]string
	// last is where cd - goes back to.
	last string
}

func (p *shellPlace) inner() *shellPlace {
	vars := map[string]string{}
	for k, v := range p.vars {
		vars[k] = v
	}
	return &shellPlace{p.dir, p.home, vars, p.last}
}

// fields are words as the shell expands them, but for globs; what only running the command would tell stays as $name.
func (p *shellPlace) fields(words ...*syntax.Word) []string {
	cfg := p.expansion()
	var out []string
	for _, w := range words {
		if fields, err := expand.Fields(cfg, w); err == nil {
			out = append(out, fields...)
		}
	}
	return out
}

// stdin is the text a here-document or a here-string of stmt gives its command.
func (p *shellPlace) stdin(stmt *syntax.Stmt) (text string) {
	for _, r := range stmt.Redirs {
		switch {
		case r.Op == syntax.WordHdoc:
			text = strings.Join(p.fields(r.Word), " ")
		case r.Hdoc != nil:
			text, _ = expand.Document(p.expansion(), r.Hdoc)
		}
	}
	return text
}

func (p *shellPlace) expansion() *expand.Config {
	return &expand.Config{
		Env: expand.FuncEnviron(func(name string) string {
			if v, ok := p.vars[name]; ok {
				return v
			}
			switch {
			case name == "IFS":
				return " \t\n"
			case name == "PWD":
				return p.dir
			case name == "HOME" && p.home != "":
				return p.home
			case strings.HasPrefix(name, "HOME "):
				return ""
			}
			return "$" + name
		}),
		CmdSubst: func(w io.Writer, _ *syntax.CmdSubst) error {
			_, err := io.WriteString(w, "$()")
			return err
		},
		ProcSubst: func(*syntax.ProcSubst) (string, error) { return "/dev/fd/63", nil },
	}
}

func (s *shellReader) script(text string, at *shellPlace) {
	for _, lang := range []syntax.LangVariant{syntax.LangBash, syntax.LangZsh} {
		if file, err := syntax.NewParser(syntax.Variant(lang)).Parse(strings.NewReader(text), ""); err == nil {
			s.walk(file, at)
			return
		}
	}
	for _, sc := range shellCommands(text, at.dir) {
		s.command(sc.words, "", &shellPlace{sc.dir, at.home, at.vars, at.last})
		s.files(sc.writes, sc.dir)
	}
}

func (s *shellReader) walk(node syntax.Node, at *shellPlace) {
	stdin := ""
	syntax.Walk(node, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Stmt:
			stdin = at.stdin(n)
		case *syntax.Subshell:
			s.statements(n.Stmts, at.inner())
			return false
		case *syntax.CmdSubst:
			s.statements(n.Stmts, at.inner())
			return false
		case *syntax.ProcSubst:
			s.statements(n.Stmts, at.inner())
			return false
		case *syntax.ForClause:
			loop, ok := n.Loop.(*syntax.WordIter)
			if !ok || loop.Name == nil {
				return true
			}
			for _, item := range loop.Items {
				s.walk(item, at)
			}
			values := at.fields(loop.Items...)
			if len(values) == 0 {
				values = []string{"$" + loop.Name.Value}
			}
			for _, v := range values {
				at.vars[loop.Name.Value] = v
				s.statements(n.Do, at)
			}
			return false
		case *syntax.Assign:
			if n.Name != nil && n.Value != nil {
				at.vars[n.Name.Value] = strings.Join(at.fields(n.Value), " ")
			}
		case *syntax.Redirect:
			switch n.Op {
			case syntax.DplIn, syntax.DplOut, syntax.Hdoc, syntax.DashHdoc, syntax.WordHdoc:
			default:
				s.files(at.fields(n.Word), at.dir)
			}
		case *syntax.CallExpr:
			s.command(at.fields(n.Args...), stdin, at)
		}
		return s.commands < readLimit
	})
}

func (s *shellReader) statements(stmts []*syntax.Stmt, at *shellPlace) {
	for _, stmt := range stmts {
		if s.commands < readLimit {
			s.walk(stmt, at)
		}
	}
}

// command judges one command, given stdin, or follows it when it changes directory or runs another.
func (s *shellReader) command(words []string, stdin string, at *shellPlace) {
	s.commands++
	for len(words) > 0 && runners[filepath.Base(words[0])] {
		i := slices.IndexFunc(words[1:], func(w string) bool {
			base := filepath.Base(w)
			return fileCommands[base] || shells[base] || base == "eval" || base == "cd"
		})
		words = words[1:]
		if i > 0 {
			words = words[i:]
		}
	}
	if len(words) == 0 || s.commands > readLimit {
		return
	}
	switch name := filepath.Base(words[0]); {
	case name == "eval":
		s.script(strings.Join(words[1:], " "), at)
	case shells[name]:
		if script, ok := shellScript(words[1:]); ok {
			s.script(script, at.inner())
		} else if file := scriptFile(words[1:]); file != "" {
			s.files([]string{file}, at.dir)
		} else {
			s.script(stdin, at.inner())
		}
	case name == "cd" || name == "pushd":
		to := slices.DeleteFunc(slices.Clone(words[1:]), func(w string) bool { return strings.HasPrefix(w, "-") })
		if len(to) == 0 && len(words) == 1 {
			to = []string{at.home}
		}
		if slices.Contains(words, "-") {
			to = []string{cmp.Or(at.last, at.dir)}
		}
		if len(to) > 0 {
			at.last, at.dir = at.dir, joinDir(at.dir, to[0])
		}
	default:
		s.files(namedFiles(words), at.dir)
		for _, target := range deletedTrees(words) {
			if path := filepath.Clean(joinDir(at.dir, strings.TrimSuffix(target, "*"))); path == "/" || s.home != "" && resolveMissing(path) == resolveMissing(s.home) {
				s.out = append(s.out, problem{ruleDestructiveCommand, "deleting " + target + " deletes the whole home directory or disk, which no agent does: delete only the paths the task names, or ask the user to run it"})
			}
		}
	}
}

// scriptFile returns the file a shell without -c runs, empty when it runs its input.
func scriptFile(args []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "/dev/stdin", !strings.HasPrefix(a, "--") && strings.HasPrefix(a, "-") && strings.Contains(a, "s"):
			return ""
		case !strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "+"):
			return a
		case namesShellOption(a):
			i++
		}
	}
	return ""
}

// files refuses those of files, as a command in dir names them, that are secret.
func (s *shellReader) files(files []string, dir string) {
	for _, file := range files {
		path := joinDir(dir, file)
		if s.seen[path] || len(s.seen) >= readLimit {
			continue
		}
		s.seen[path] = true
		if slices.ContainsFunc(matching(path), func(path string) bool {
			// A directory whose files are secret is named to reach them.
			return s.secret(path) || s.secret(filepath.Join(path, "_"))
		}) {
			s.out = append(s.out, secretRefusal(file))
		}
	}
}

// matching is path and the files it matches as the shell expands it, which leaves out hidden ones it does not name.
func matching(path string) []string {
	paths := []string{path}
	if !strings.ContainsAny(path, "*?[") {
		return paths
	}
	found, _ := filepath.Glob(path)
	for _, f := range found {
		if strings.HasPrefix(filepath.Base(path), ".") || !strings.HasPrefix(filepath.Base(f), ".") {
			paths = append(paths, f)
		}
	}
	return paths
}

// namedFiles returns the files a command names to read or write them.
func namedFiles(words []string) []string {
	name := filepath.Base(words[0])
	if !fileCommands[name] {
		return nil
	}
	if name == "git" {
		sub, args, dir := gitSubcommand(words[1:], "")
		reader, ok := map[string]string{"grep": "grep", "diff": "cat", "blame": "cat"}[sub]
		if !ok {
			return nil
		}
		args = slices.DeleteFunc(slices.Clone(args), func(w string) bool {
			return strings.HasPrefix(w, ":!") || strings.HasPrefix(w, ":^") || strings.HasPrefix(w, ":(exclude")
		})
		files := namedFiles(append([]string{reader}, args...))
		for i, f := range files {
			files[i] = joinDir(dir, f)
		}
		return files
	}
	if strings.HasSuffix(name, "grep") {
		name = "grep"
	}
	values := valueOptions[name]
	pattern, patterned := patternCommands[name], patternCommands[name]
	var files []string
	// dir is where tar -C goes before it reads the names after it.
	dir := ""
	for i := 1; i < len(words); i++ {
		w, opt := words[i], words[i]
		short := len(w) > 2 && w[0] == '-' && w[1] != '-'
		if at := strings.IndexAny(w, curlValues); short && name == "curl" && at > 0 {
			w = "-" + w[at:]
			opt, short = w[:2], len(w) > 2
			if short {
				opt = ""
			}
		} else if short {
			opt = "-" + w[len(w)-1:]
		}
		key, value, assigned := strings.Cut(w, "=")
		next := words[min(i+1, len(words)-1)]
		switch {
		case name == "curl" || name == "wget":
			if m := sentFile.FindStringSubmatch(w); m != nil && name == "curl" {
				files = append(files, m[1])
				for _, f := range strings.Split(m[1], ",") {
					files = append(files, strings.Trim(f, `"`))
				}
			} else if local, err := url.Parse(strings.TrimPrefix(w, "--url=")); err == nil && local.Scheme == "file" && name == "curl" {
				files = append(files, local.Path)
			} else if before, file, sent := strings.Cut(next, "@"); sent && name == "curl" && namedSentFile[w] && !strings.Contains(before, "=") {
				files = append(files, file)
			} else if short && values[w[:2]] {
				files = append(files, w[2:])
			} else if values[opt] {
				files = append(files, next)
			} else if assigned && values[key] {
				files = append(files, value)
			}
		case name == "tar" && (opt == "-C" || w == "--directory" || key == "--directory"):
			if !assigned {
				i, value = i+1, next
			}
			dir = joinDir(dir, value)
			files = append(files, dir)
		case name == "zip" && (w == "-x" || w == "-i"):
			return files
		case name == "jq" && (w == "--arg" || w == "--argjson"):
			i += 2
		case name == "jq" && (w == "--slurpfile" || w == "--rawfile"):
			i += 2
			files = append(files, words[min(i, len(words)-1)])
		case name == "yq" && pattern && (w == "e" || w == "eval" || w == "ea" || w == "eval-all"):
		case patterned && short && w[1] == 'f':
			files, pattern = append(files, w[2:]), false
		case patterned && (short && w[1] == 'e' || key == "--regexp" && assigned || key == "--expression" && assigned):
			pattern = false
		case patterned && (opt == "-f" || w == "--file" || w == "--from-file"):
			pattern = false
		case patterned && (opt == "-e" || w == "--regexp" || w == "--expression"):
			i++
			pattern = false
		case values[opt]:
			i++
		case strings.HasPrefix(w, "-") || name == "dd":
			if assigned && (name == "dd" || fileOptions[key]) {
				files = append(files, value)
			}
		case w == "":
			// The suffix of sed -i '' on macOS.
		case pattern:
			pattern = false
		case (name == "scp" || name == "rsync") && strings.Contains(strings.SplitN(w, "/", 2)[0], ":"):
			// A file on another host.
		default:
			files = append(files, joinDir(dir, w))
		}
	}
	return files
}

// deletedTrees returns what a recursive rm deletes.
func deletedTrees(words []string) []string {
	if filepath.Base(words[0]) != "rm" {
		return nil
	}
	recursive := false
	var targets []string
	for _, w := range words[1:] {
		switch {
		case strings.HasPrefix(w, "--"):
			recursive = recursive || w == "--recursive"
		case strings.HasPrefix(w, "-"):
			recursive = recursive || strings.ContainsAny(w, "rR")
		default:
			targets = append(targets, w)
		}
	}
	if !recursive {
		return nil
	}
	return targets
}
