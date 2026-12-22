package permission

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// editors are the commands on files that acceptEdits mode runs without asking, with the options it accepts.
var editors = map[string]*regexp.Regexp{
	"mkdir": regexp.MustCompile("^-[pv]+$"), "touch": regexp.MustCompile("^--$"), "rm": regexp.MustCompile("^-[dfirRv]+$"), "rmdir": regexp.MustCompile("^-v$"),
	"mv": regexp.MustCompile("^-[finv]+$"), "cp": regexp.MustCompile("^-[finpv]+$"), "sed": regexp.MustCompile("^-(?:[nEr]+|i)$"),
}

// sedScript is one deletion, print or substitution. Other commands and flags of sed read and write files or run programs.
var sedScript = regexp.MustCompile(`^(?:(?:\d+|\$|/[^/\\\n]+/)(?:,(?:\d+|\$|/[^/\\\n]+/))?)?(?:[dp]|s(?:` +
	`/(?:[^/\\\n]|\\[^\n])*/(?:[^/\\\n]|\\[^\n])*/|\|(?:[^|\\\n]|\\[^\n])*\|(?:[^|\\\n]|\\[^\n])*\||#(?:[^#\\\n]|\\[^\n])*#(?:[^#\\\n]|\\[^\n])*#)[gpI\d]*)$`)

// editsInside reports whether a command only changes files of the working directory that are not protected, from each
// of places, where it may run.
func editsInside(words []string, unsure []bool, places []string, dirs Dirs) bool {
	name, args := words[0], words[1:]
	accepted, ok := editors[name]
	if !ok || !dirs.AcceptEdits || len(places) == 0 || slices.Contains(unsure, true) {
		return false
	}
	scripts := 0
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		option := args[0]
		args = args[1:]
		if option == "--" {
			break
		}
		if name == "sed" && option == "-e" && len(args) > 0 && sedScript.MatchString(args[0]) {
			scripts++
			args = args[1:]
		} else if !accepted.MatchString(option) {
			return false
		}
		// On macOS -i takes the suffix of a copy as its own word.
		if name == "sed" && option == "-i" && len(args) > 0 && args[0] == "" {
			args = args[1:]
		}
	}
	if name == "sed" && scripts == 0 {
		if len(args) == 0 || !sedScript.MatchString(args[0]) {
			return false
		}
		args = args[1:]
	}
	copies := name == "mv" || name == "cp"
	if len(args) == 0 || copies && len(args) == 1 || slices.ContainsFunc(args, func(arg string) bool {
		return arg == "" || strings.ContainsAny(arg[:1], "-~") || strings.Contains(arg, "\\")
	}) {
		return false
	}
	return !slices.ContainsFunc(places, func(dir string) bool {
		var files []string
		for i, arg := range args {
			file := absolute(arg, dir)
			stat, err := os.Stat(file)
			isDir := err == nil && stat.IsDir()
			if copies && i == len(args)-1 && isDir {
				for _, source := range args[:i] {
					files = append(files, filepath.Join(file, filepath.Base(absolute(source, dir))))
				}
				continue
			}
			// A copied directory could write through links in the one it lands on.
			if isDir && (name == "cp" || holdsProtected(file, dirs)) {
				return true
			}
			files = append(files, file)
		}
		return slices.ContainsFunc(files, func(file string) bool {
			return Resolve(file, dirs) == realPath(dirs.Cwd) || !InWorkingDir(file, dirs) || Protected(file, dirs)
		})
	})
}

// holdsProtected reports whether a directory holds a protected entry, or cannot be read.
func holdsProtected(dir string, dirs Dirs) bool {
	entries, err := os.ReadDir(dir)
	return err != nil || slices.ContainsFunc(entries, func(e os.DirEntry) bool { return Protected(filepath.Join(dir, e.Name()), dirs) })
}
