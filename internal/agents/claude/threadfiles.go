package claude

import (
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/pavp/bushi/internal/taskdoc"
)

// threadFilesRefusal refuses, inside a thread, an edit of rel (repository-relative, with symlinks
// resolved) that no ## Slices path or glob of the thread's own slices holds. Writes through Bash are not
// seen here, and commits and launches never call it.
func threadFilesRefusal(cwd, rel string) (string, error) {
	doc := gateDocument(cwd)
	if doc == "" {
		return "", nil
	}
	src, err := os.ReadFile(doc)
	if err != nil {
		return "", err
	}
	if taskdoc.FrontmatterValue(src, "thread") == "" {
		return "", nil
	}
	surfaces := taskdoc.SliceSurfaces(src)
	var own []string
	for _, row := range taskdoc.SliceRows(src) {
		for _, p := range surfaces[row.Number].Paths {
			if surfaceHolds(p, rel) {
				return "", nil
			}
			own = append(own, p)
		}
	}
	files := "none"
	if len(own) > 0 {
		files = strings.Join(own, ", ")
	}
	return fmt.Sprintf("%s is outside this thread's files (%s), and a thread edits only its own slices' files: log the change it needs word for word, stop, and tell the user it goes to the coordinator, which owns that file.", rel, files), nil
}

// surfaceHolds says whether path or glob p names rel or a directory holding it: as the start rule reads
// them, a bare path may be a directory, and so may a glob's match.
func surfaceHolds(p, rel string) bool {
	pat, segs := strings.Split(p, "/"), strings.Split(rel, "/")
	for i := 1; i <= len(segs); i++ {
		if matchSegments(pat, segs[:i]) {
			return true
		}
	}
	return false
}

// matchSegments matches path segments against pattern segments, where ** matches any number of segments.
func matchSegments(pat, segs []string) bool {
	if len(pat) == 0 {
		return len(segs) == 0
	}
	if pat[0] == "**" {
		for i := 0; i <= len(segs); i++ {
			if matchSegments(pat[1:], segs[i:]) {
				return true
			}
		}
		return false
	}
	if len(segs) == 0 {
		return false
	}
	ok, _ := path.Match(pat[0], segs[0])
	return ok && matchSegments(pat[1:], segs[1:])
}
