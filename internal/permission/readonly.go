package permission

import (
	"regexp"
	"slices"
	"strings"
)

// readers are the commands that only read, each with its options that need an answer: those that read a list of files
// or start another program.
var readers = map[string]*regexp.Regexp{
	"cat": nil, "head": nil, "tail": nil, "ls": nil, "stat": nil,
	"wc":   regexp.MustCompile("^--f"),
	"du":   regexp.MustCompile("^-[A-Za-z]*X|^--(?:fi|exclude-f)"),
	"diff": regexp.MustCompile("^-[A-Za-z]*[Xl]|^--(?:pag|exclude-f|from|to-)"),
	"grep": regexp.MustCompile("^-[A-Za-z]*f|^--(?:fi|exclude-f)"),
	"git":  regexp.MustCompile("^-[OX]|^--(?:ou|ext|exclude-f|show-s)"),
}

var gitReads = []string{"status", "log", "diff", "show", "rev-parse", "ls-files"}

// findTests are the words find takes in an expression without running a program, writing or opening a list of files.
var findTests = regexp.MustCompile(`^-(?:\d+[a-zA-Z]*|i?name|i?path|i?wholename|i?regex|regextype|type|size|[acm](?:time|min)|empty|maxdepth|mindepth|` +
	`depth|prune|print0?|ls|or?|a|and|not|xdev|mount|follow|perm|user|group|links|readable|executable|writable|true|false|quit|[HLPEXdsx]+)$`)

// dotGlob is a pattern that may match "..".
var dotGlob = regexp.MustCompile(`(?:^|/)\.[^/]*[*?[]|(?:^|/)\.\.(?:/|$)`)

// readsOnly reports whether a command, given by its words and by whether the shell may expand each, is of the built-in
// set that needs no rule, and reads only paths that inside accepts from each of places, where the command may run.
func readsOnly(words []string, unsure []bool, places []string, inside func(path string) bool) bool {
	name, args := words[0], words[1:]
	reads := func(path string, expanding bool) bool {
		if strings.ContainsAny(path, "\\") || expanding && (strings.ContainsAny(path, "$`{") || !strings.ContainsAny(path, "*?[") || dotGlob.MatchString(path)) ||
			strings.HasPrefix(path, "~") {
			return false
		}
		return len(places) > 0 && !slices.ContainsFunc(places, func(dir string) bool { return !inside(absolute(path, dir)) })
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
	asks, ok := readers[name]
	if !ok {
		return false
	}
	pattern := name == "grep"
	if name == "git" {
		if len(args) > 0 && args[0] == "--no-pager" {
			args = args[1:]
		}
		// Git runs what the configuration of another repository names.
		if len(args) == 0 || !slices.Contains(gitReads, args[0]) || len(places) != 1 || slices.Contains(unsure, true) {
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
			value = false
		case options && arg == "--":
			options = false
		case options && len(arg) > 1 && arg[0] == '-':
			if unsure[i] || strings.Contains(arg, `\`) || asks != nil && asks.MatchString(arg) {
				return false
			}
			if _, path, ok := strings.Cut(arg, "="); ok && arg[1] == '-' && !reads(path, false) {
				return false
			}
			if name == "grep" && arg[1] != '-' {
				// The first letter that takes a value is the last option of a cluster.
				if at := strings.IndexAny(arg, "eABCDdm"); at > 0 {
					value = at == len(arg)-1
					pattern = pattern && arg[at] != 'e'
				}
			} else if name == "grep" && strings.HasPrefix(arg, "--reg") {
				return false
			}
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
	expression := false
	for _, arg := range args {
		switch {
		case slices.Contains([]string{"(", ")", "!", ",", `\(`, `\)`, `\!`}, arg):
			expression = true
		case strings.HasPrefix(arg, "-"):
			if !findTests.MatchString(arg) {
				return false
			}
			expression = expression || !strings.Contains("-H-L-P-E-X-d-s-x", arg)
		case strings.Contains(arg, `\`) || !expression && !reads(arg, false):
			return false
		}
	}
	return true
}
