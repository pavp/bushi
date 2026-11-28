package doctor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/check"
)

// pathFinding warns when PATH holds more than one distinct bushi binary; symlinks to the same file count once.
func pathFinding(path string) check.Finding {
	f := check.Finding{ID: "bushi-on-path", Level: check.OK, Consumers: []check.Consumer{check.Doctor}}
	var found []string
	seen := map[string]bool{}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, "bushi")
		info, err := os.Stat(p)
		if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			continue
		}
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			real = p
		}
		if !seen[real] {
			seen[real] = true
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		f.Message = "no bushi on PATH"
	case 1:
		f.Message = "one bushi on PATH: " + found[0]
	default:
		f.Level = check.Warn
		f.Message = fmt.Sprintf("PATH holds %d different bushi binaries: %s", len(found), strings.Join(found, ", "))
		f.Remedy = fmt.Sprintf("keep one; %s is the one that runs", found[0])
	}
	return f
}
