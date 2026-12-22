package permission

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// editors are the commands on files that acceptEdits mode runs without asking, with the options it accepts.
var editors = map[string]*regexp.Regexp{
	"mkdir": regexp.MustCompile("^-[pv]+$"), "touch": regexp.MustCompile("^--$"), "rm": regexp.MustCompile("^-[dfirRv]+$"), "rmdir": regexp.MustCompile("^-v$"),
	"mv": regexp.MustCompile("^-[finv]+$"), "cp": regexp.MustCompile("^-[finpv]+$"), "sed": regexp.MustCompile("^-(?:[nEr]+|i)$"),
}

// sedScript is one deletion, print or substitution. Other commands and flags of sed read and write files or run programs,
// and brackets may hide the end of a pattern, so only plain sets are read.
var sedScript = func() *regexp.Regexp {
	pattern := func(end string) string { return `(?:[^\\\n\[` + end + `]|\\[^\n]|\[\^?[\w .,-]+\])` }
	address := `(?:\d+|\$|/` + pattern("/") + `+/)`
	var substitutions []string
	for _, end := range []string{"/", "|", "#"} {
		quoted := regexp.QuoteMeta(end)
		substitutions = append(substitutions, quoted+pattern(end)+"*"+quoted+`(?:[^\\\n`+end+`]|\\[^\n])*`+quoted)
	}
	return regexp.MustCompile("^(?:" + address + "(?:," + address + ")?)?(?:[dp]|s(?:" + strings.Join(substitutions, "|") + `)[gpI\d]*)$`)
}()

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
		// On macOS -i takes the next word as the suffix of a copy, whatever it is.
		if name == "sed" && option == "-i" && runtime.GOOS == "darwin" {
			if len(args) == 0 || args[0] != "" {
				return false
			}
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
					source = absolute(source, dir)
					target := filepath.Join(file, filepath.Base(source))
					if name == "mv" && movesProtected(source, target, dirs) {
						return true
					}
					files = append(files, target)
				}
				continue
			}
			if name == "mv" && i == 0 && len(args) == 2 && movesProtected(file, absolute(args[1], dir), dirs) {
				return true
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

// movesProtected reports whether a move from source to target puts a file in a protected place, or moves too many to look.
func movesProtected(source, target string, dirs Dirs) bool {
	seen := 0
	return filepath.WalkDir(source, func(path string, _ os.DirEntry, err error) error {
		seen++
		if err == nil && (seen > maxMatches || Protected(target+strings.TrimPrefix(path, source), dirs)) {
			return os.ErrPermission
		}
		return err
	}) != nil
}
