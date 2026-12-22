package permission

import (
	"os"
	"regexp"
	"slices"
	"strings"
)

// reader is a command that only reads: all its accepted options, and those of them whose value is the next word. A
// program may read a word it does not list as another option, a value or a file, so nothing else passes, and those
// that follow the links met in a directory are left out.
type reader struct{ options, valued *regexp.Regexp }

func readerOf(options, valued string) reader {
	return reader{regexp.MustCompile("^(?:" + options + ")$"), regexp.MustCompile("^(?:" + valued + ")$")}
}

const count = `-[nc][+-]?\d+|-\d+|--(?:lines|bytes)=[+-]?\d+|`

var readers = map[string]reader{
	"cat":  readerOf(`-[benstuvAET]+`, "-"),
	"head": readerOf(count+`-[qv]+`, "-[nc]"),
	"tail": readerOf(count+`-[fFqrv]+`, "-[nc]"),
	"ls":   readerOf(`-[1AaBCcdFfGghiklmnopqRrSstuxH]+|--(?:all|almost-all|directory|human-readable|recursive|reverse|color(?:=\w+)?)`, "-"),
	"stat": readerOf(`-[Lqrsx]+|--(?:format|printf)=.*`, "-[cft]"),
	"wc":   readerOf(`-[clmwL]+|--(?:lines|words|bytes|chars)`, "-"),
	"du":   readerOf(`-[achkmgsxHP]+|-d\d+|--(?:max-depth=\d+|summarize|human-readable|all|total)`, "-d"),
	"diff": readerOf(`-[abBcdiNpqstuwy]+|-[UC]\d+|--(?:brief|new-file|side-by-side|unified(?:=\d+)?|color(?:=\w+)?|`+
		`ignore-(?:case|all-space|space-change|blank-lines))`, "-[UC]"),
	"grep": readerOf(`-[EFGPHILUabchilnoqrsvwxz]+|-[EFGPHILUabchilnoqrsvwxz]*[ABCm]\d+|-\d+|--(?:(?:include|exclude|exclude-dir)=[^/]*|`+
		`color(?:=\w+)?|ignore-case|line-number|recursive|count|files-with-matches|files-without-match|only-matching|word-regexp|`+
		`fixed-strings|extended-regexp|invert-match|no-messages|no-filename|with-filename)`, "-[EFGPHILUabchilnoqrsvwxz]*[eABCm]"),
	"git": readerOf(`-\d+|-n\d+|-[UMC]\d+|-[abcdkmopRstuvwz]+|--(?:oneline|graph|all|stat|shortstat|numstat|name-only|name-status|cached|staged|`+
		`short|branch|merges|no-merges|first-parent|follow|reverse|patch|no-patch|summary|quiet|verify|show-toplevel|show-prefix|`+
		`git-dir|is-inside-work-tree|abbrev-ref|abbrev-commit|others|modified|deleted|exclude-standard|no-color|no-ext-diff|no-textconv|`+
		`ignore-(?:all-space|space-change|blank-lines)|(?:porcelain|decorate|color|word-diff|untracked-files|abbrev|find-renames|unified)(?:=\w+)?|`+
		`(?:diff-filter|max-count|skip)=\w+|(?:since|until|after|before|author|grep|date|format|pretty)=.*)`, "-n"),
}

var signatureFormat = regexp.MustCompile("%[+ -]?G")

var gitReads = []string{"status", "log", "diff", "show", "rev-parse", "ls-files"}

// The words find takes in an expression without running a program or writing, those with a value apart.
var (
	findOptions = regexp.MustCompile(`^-[HPEXdsx]$`)
	findTests   = regexp.MustCompile(`^(?:-(?:empty|depth|prune|print0?|ls|or?|a|and|not|xdev|mount|readable|executable|writable|true|false|quit)|\\?[()!])$`)
	findValued  = regexp.MustCompile(`^-(?:i?name|i?path|i?wholename|i?regex|regextype|type|size|[acm](?:time|min)|maxdepth|mindepth|perm|user|group|links)$`)
)

// dotGlob is a pattern that may match "..".
var dotGlob = regexp.MustCompile(`(?:^|/)\.[^/]*[*?[]|(?:^|/)\.\.(?:/|$)`)

// readsOnly reports whether a command, given by its words and by whether the shell may expand each, is of the built-in
// set that needs no rule, and reads only in the working directory from each of places, where the command may run.
func readsOnly(words []string, unsure []bool, places []string, dirs Dirs) bool {
	name, args := words[0], words[1:]
	reads := func(path string, expanding bool) bool {
		if strings.ContainsAny(path, "\\") || expanding && (strings.ContainsAny(path, "$`{") || !strings.ContainsAny(path, "*?[") || dotGlob.MatchString(path)) ||
			strings.HasPrefix(path, "~") {
			return false
		}
		return len(places) > 0 && !slices.ContainsFunc(places, func(dir string) bool {
			// Given a directory, diff follows the links in it, and a pattern may match one.
			if stat, err := os.Stat(absolute(path, dir)); name == "diff" && (expanding || err == nil && stat.IsDir()) {
				return true
			}
			return !InWorkingDir(absolute(path, dir), dirs) || expanding && !globInside(path, dir, dirs)
		})
	}
	switch name {
	case "echo":
		for i, arg := range args {
			if unsure[i+1] && strings.ContainsAny(strings.ReplaceAll(arg, "$?", ""), "$`*?[{") {
				return false
			}
		}
		return true
	case "pwd", "which":
		return !slices.Contains(unsure, true) && !slices.ContainsFunc(args, func(arg string) bool {
			return strings.HasPrefix(arg, "-") && arg != "-a" && !(name == "pwd" && (arg == "-L" || arg == "-P"))
		})
	case "cd":
		return len(args) == 1 && args[0] != "" && !strings.HasPrefix(args[0], "-") && !unsure[1] && reads(args[0], false)
	case "find":
		return !slices.Contains(unsure, true) && reads(".", false) && findReads(args, reads)
	}
	command, ok := readers[name]
	if !ok {
		return false
	}
	pattern := name == "grep"
	if name == "git" {
		if len(args) > 0 && args[0] == "--no-pager" {
			args = args[1:]
		}
		// Git runs what the configuration of another repository names, and a format with %G the program that checks
		// signatures.
		if len(args) == 0 || !slices.Contains(gitReads, args[0]) || len(places) != 1 || slices.Contains(unsure, true) ||
			isGitDir(dirs.Cwd) || slices.ContainsFunc(args, signatureFormat.MatchString) {
			return false
		}
		args = args[1:]
	}
	unsure = unsure[len(words)-len(args):]
	options, value := true, false
	var paths []int
	for i, arg := range args {
		switch {
		case value:
			// Where the option takes no value, this word is a file.
			if strings.HasPrefix(arg, "-") || !reads(arg, unsure[i]) {
				return false
			}
			value = false
		case options && arg == "--":
			options = false
		case options && len(arg) > 1 && arg[0] == '-':
			value = command.valued.MatchString(arg)
			// On macOS an option after a file is another file.
			if unsure[i] || !value && !command.options.MatchString(arg) || len(paths) > 0 && !reads(arg, false) {
				return false
			}
			pattern = pattern && !(value && strings.HasSuffix(arg, "e"))
		default:
			paths = append(paths, i)
		}
	}
	// A pattern the shell expands may become more words, and those are paths.
	if pattern && len(paths) > 0 && !unsure[paths[0]] {
		paths = paths[1:]
	}
	if (len(paths) == 0 || name == "git") && !reads(".", false) {
		return false
	}
	return !slices.ContainsFunc(paths, func(i int) bool { return !reads(args[i], unsure[i]) })
}

func findReads(args []string, reads func(path string, expanding bool) bool) bool {
	value, leading := false, true
	for _, arg := range args {
		switch {
		case value:
			if value = false; strings.HasPrefix(arg, "-") && !findNumber.MatchString(arg) {
				return false
			}
		case leading && findOptions.MatchString(arg), findTests.MatchString(arg):
		case findValued.MatchString(arg):
			value = true
		case strings.HasPrefix(arg, "-") || !reads(arg, false):
			return false
		}
		leading = leading && findOptions.MatchString(arg)
	}
	return true
}

var findNumber = regexp.MustCompile(`^-\d+\w?$`)
