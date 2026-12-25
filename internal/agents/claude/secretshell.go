package claude

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// fileCommands are the commands that read or write what is in the files they name. One that only uses a file, such as
// ssh -i or docker --env-file, is not here.
var fileCommands = setOf("cat tac head tail less more bat nl sort uniq cut paste wc diff cmp comm fold column rev split base64 base32 xxd od hexdump strings " +
	"grep egrep fgrep zgrep rg ag sed awk gawk jq yq cp mv rm ln install rsync tee truncate shred dd tar zip gzip gunzip zcat curl open code vi vim nano source .")

// runners are the commands that run the command among their own words.
var runners = setOf("sudo doas xargs timeout nice exec stdbuf")

// patternValues are the commands whose first operand is a pattern or a script, not a file, with their options whose
// value is no file either.
var patternValues = map[string][]string{
	"grep": {"-A", "-B", "-C", "-m"}, "egrep": {"-A", "-B", "-C", "-m"}, "fgrep": {"-A", "-B", "-C", "-m"}, "zgrep": {"-A", "-B", "-C", "-m"},
	"rg": {"-A", "-B", "-C", "-m", "-g", "-t", "-T", "--glob", "--type"}, "ag": {"-A", "-B", "-C", "-m", "-G"},
	"sed": {}, "awk": {"-F", "-v"}, "gawk": {"-F", "-v"}, "jq": {}, "yq": {},
}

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
func secretShellProblems(command, cwd string) []problem {
	if isUnserved(ruleSecretFiles) && isUnserved(ruleDestructiveCommand) {
		return nil
	}
	home, _ := os.UserHomeDir()
	secret := secretFiles(cwd)
	var out []problem
	for _, sc := range everyShellCommand(command, cwd) {
		words := withoutKeywords(sc.words)
		if sc.first != "" {
			words = append([]string{sc.first}, words...)
		}
		if len(words) > 0 && runners[filepath.Base(words[0])] {
			words = words[max(0, slices.IndexFunc(words, func(w string) bool { return fileCommands[filepath.Base(w)] })):]
		}
		absolute := func(word string) string {
			word = os.Expand(word, func(name string) string {
				if v, ok := sc.env[name]; ok {
					return v
				}
				if name == "HOME" {
					return home
				}
				return "$" + name
			})
			if word == "~" || strings.HasPrefix(word, "~/") {
				word = home + word[1:]
			}
			return joinDir(underHome(sc.dir, home), word)
		}
		for _, file := range slices.Concat(sc.writes, sc.reads, namedFiles(words)) {
			if slices.ContainsFunc(matching(absolute(file)), func(path string) bool {
				// A directory whose files are secret is named to reach them.
				return secret(path) || secret(filepath.Join(path, "_"))
			}) {
				out = append(out, secretRefusal(file))
			}
		}
		for _, target := range deletedTrees(words) {
			if path := filepath.Clean(strings.TrimSuffix(absolute(target), "*")); path == "/" || home != "" && resolveMissing(path) == resolveMissing(home) {
				out = append(out, problem{ruleDestructiveCommand, "deleting " + target + " deletes the whole home directory or disk, which no agent does: delete only the paths the task names, or ask the user to run it"})
			}
		}
	}
	return out
}

// underHome is dir with the home in place of the ~ or $HOME a cd named, which shellCommands joins as plain names.
func underHome(dir, home string) string {
	for _, name := range []string{"/~", "/$HOME", "/${HOME}"} {
		if i := strings.LastIndex(dir+"/", name+"/"); i >= 0 {
			return filepath.Join(home, dir[i+len(name):])
		}
	}
	return dir
}

// everyShellCommand is shellCommands with the commands eval runs and those substituted inside double quotes.
func everyShellCommand(command, cwd string) []shellCommand {
	out := shellCommands(command, cwd)
	for _, sc := range out {
		if words := withoutKeywords(sc.words); len(words) > 1 && words[0] == "eval" {
			out = append(out, everyShellCommand(strings.Join(words[1:], " "), sc.dir)...)
		}
	}
	r := []rune(command)
	quoted := false
	for i := 0; i < len(r); i++ {
		switch {
		case r[i] == '\\':
			i++
		case r[i] == '"':
			quoted = !quoted
		case r[i] == '\'' && !quoted:
			for i++; i < len(r) && r[i] != '\''; i++ {
			}
		case quoted && (r[i] == '`' || r[i] == '$' && i+1 < len(r) && r[i+1] == '('):
			end := substitutionEnd(r, i)
			out = append(out, everyShellCommand(strings.Trim(string(r[i+1:end]), "("), cwd)...)
			i = end
		}
	}
	return out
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
	if len(words) == 0 || !fileCommands[filepath.Base(words[0])] {
		return nil
	}
	name := filepath.Base(words[0])
	values, pattern := patternValues[name]
	patterned := pattern
	var files []string
	for i := 1; i < len(words); i++ {
		w, opt := words[i], words[i]
		if len(w) > 2 && w[0] == '-' && w[1] != '-' {
			opt = "-" + w[len(w)-1:]
		}
		_, value, assigned := strings.Cut(w, "=")
		switch {
		case name == "curl":
			// curl sends the file after an @ or -T; its other files are certificates and keys it only uses.
			if w == "-T" || w == "--upload-file" {
				files = append(files, words[min(i+1, len(words)-1)])
			} else if at := strings.Index(w, "@"); at == 0 || at > 0 && w[at-1] == '=' || strings.HasPrefix(w, "-d@") {
				files = append(files, w[at+1:])
			}
		case patterned && strings.HasPrefix(w, "-f") && len(w) > 2:
			files, pattern = append(files, w[2:]), false
		case patterned && (opt == "-f" || w == "--file" || w == "--from-file"):
			pattern = false
		case patterned && (opt == "-e" || w == "--regexp" || w == "--expression"):
			i++
			pattern = false
		case patterned && (strings.HasPrefix(w, "-e") || strings.HasPrefix(w, "--regexp=") || strings.HasPrefix(w, "--expression=")):
			pattern = false
		case slices.Contains(values, opt):
			i++
		case strings.HasPrefix(w, "-") || name == "dd":
			if assigned {
				files = append(files, value)
			}
		case w == "":
			// sed -i '' on macOS.
		case pattern:
			pattern = false
		default:
			files = append(files, w)
		}
	}
	return files
}

// deletedTrees returns what a recursive rm deletes.
func deletedTrees(words []string) []string {
	if len(words) == 0 || filepath.Base(words[0]) != "rm" {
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
