package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/config"
)

// stateArea is a directory of Bushi's state with the paths inside it that stay writable.
type stateArea struct {
	dir    string
	except []string
}

// stateAreas are the state directories as seen from dir: the git common directory's bushi/ but its evidence
// folder, the worktree's own git directory's bushi/, and stateDir's bushi/ but config.json.
func stateAreas(dir, stateDir string) []stateArea {
	var areas []stateArea
	if out, err := gitOutput(dir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--absolute-git-dir"); err == nil {
		if dirs := strings.Split(out, "\n"); len(dirs) == 2 {
			common, own := filepath.Join(realPath(dirs[0]), "bushi"), filepath.Join(realPath(dirs[1]), "bushi")
			areas = append(areas, stateArea{common, []string{filepath.Join(common, "evidence")}})
			if own != common {
				areas = append(areas, stateArea{dir: own})
			}
		}
	}
	if stateDir != "" {
		cfg := resolveMissing(stateDir)
		areas = append(areas, stateArea{filepath.Join(cfg, "bushi"), []string{config.Path(cfg)}})
	}
	return areas
}

// isState reports whether path, absolute and resolved, lies in one of the areas.
func isState(areas []stateArea, path string) bool {
	return slices.ContainsFunc(areas, func(a stateArea) bool {
		return within(a.dir, path) && !slices.ContainsFunc(a.except, func(e string) bool { return within(e, path) })
	})
}

// isStateAnywhere is isState that also finds the state of the repository holding path, whatever directory the
// areas were read from.
func isStateAnywhere(areas []stateArea, path string) bool {
	if isState(areas, path) {
		return true
	}
	if !slices.Contains(strings.Split(path, string(filepath.Separator)), "bushi") {
		return false
	}
	dir := filepath.Dir(path)
	for dir != filepath.Dir(dir) {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			break
		}
		dir = filepath.Dir(dir)
	}
	return isState(stateAreas(dir, ""), path)
}

func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// stateRefusal names the state path an edit or shell write would change and the next step.
func stateRefusal(path string) string {
	return fmt.Sprintf("%s is Bushi's state, which only Bushi's hooks and commands write: leave it as it is; if it looks wrong, tell the user, who edits Bushi's state themselves or types %q or %q", path, releaseWords, skipWords)
}

// editStateRefusal is stateRefusal for an Edit or Write of path from cwd, empty when path is not state.
func editStateRefusal(cwd, stateDir, path string) string {
	if path == "" {
		return ""
	}
	abs := resolveMissing(joinDir(cwd, path))
	if !isStateAnywhere(stateAreas(cwd, stateDir), abs) {
		return ""
	}
	return "this edit was not run: " + stateRefusal(path)
}

// stateProblems returns a problem for each path a Bash command writes into Bushi's state: redirect targets
// and the files of rm, mv, cp, tee, sed -i and truncate. Words holding a variable or command substitution
// are not evaluated, so this is a tripwire, not a boundary.
func stateProblems(command, cwd, stateDir string) []problem {
	var out []problem
	areas := map[string][]stateArea{}
	for _, sc := range shellCommands(command, cwd) {
		for _, target := range append(slices.Clone(sc.writes), writtenFiles(sc.words)...) {
			if strings.ContainsAny(target, "$`") {
				continue
			}
			if rest, ok := strings.CutPrefix(target, "~/"); ok {
				home, err := os.UserHomeDir()
				if err != nil {
					continue
				}
				target = filepath.Join(home, rest)
			}
			if _, ok := areas[sc.dir]; !ok {
				areas[sc.dir] = stateAreas(sc.dir, stateDir)
			}
			if isStateAnywhere(areas[sc.dir], resolveMissing(joinDir(sc.dir, target))) {
				p := problem{ruleBushiState, stateRefusal(target)}
				if !slices.Contains(out, p) {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

// writtenFiles returns the files a write command changes: every operand of rm, mv and tee, the
// destination of cp, and the file operands of sed -i and truncate.
func writtenFiles(words []string) []string {
	if len(words) == 0 {
		return nil
	}
	var values, targets map[string]bool
	switch filepath.Base(words[0]) {
	case "rm", "tee":
	case "mv", "cp":
		values, targets = map[string]bool{"-S": true, "--suffix": true}, map[string]bool{"-t": true, "--target-directory": true}
	case "truncate":
		values = map[string]bool{"-s": true, "--size": true, "-r": true, "--reference": true}
	case "sed":
		if !slices.ContainsFunc(words[1:], sedInPlace) {
			return nil
		}
		values = map[string]bool{"-e": true, "--expression": true, "-f": true, "--file": true, "-l": true, "--line-length": true}
	default:
		return nil
	}
	var operands, files []string
	for i := 1; i < len(words); i++ {
		w := words[i]
		switch {
		case w == "--":
			operands = append(operands, words[i+1:]...)
			i = len(words)
		case targets[w] && i+1 < len(words):
			i++
			files = append(files, words[i])
		case values[w]:
			i++
		case strings.HasPrefix(w, "--target-directory="):
			files = append(files, strings.TrimPrefix(w, "--target-directory="))
		case strings.HasPrefix(w, "-") && w != "-":
		default:
			operands = append(operands, w)
		}
	}
	if filepath.Base(words[0]) == "cp" {
		// cp reads its sources; only the destination is written.
		if len(files) > 0 || len(operands) == 0 {
			return files
		}
		return []string{operands[len(operands)-1]}
	}
	// sed's script is read as a path too: it never resolves into the state directories.
	return append(files, operands...)
}

// sedInPlace is -i or --in-place, alone, with a suffix, or in a cluster of short options such as -Ei.
func sedInPlace(w string) bool {
	if w == "--in-place" || strings.HasPrefix(w, "--in-place=") {
		return true
	}
	if !strings.HasPrefix(w, "-") || strings.HasPrefix(w, "--") {
		return false
	}
	flags := w[1:]
	if i := strings.IndexAny(flags, "efl"); i >= 0 {
		flags = flags[:i]
	}
	return strings.Contains(flags, "i")
}
