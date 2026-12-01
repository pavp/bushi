package claude

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	evidenceWarnBytes      = 100 << 20
	evidenceWarnBranchless = 50
	evidenceWarnEvery      = 7 * 24 * time.Hour
)

// evidenceWarning tells the user, at most once every evidenceWarnEvery per repository, that the repository's
// evidence folder has grown past evidenceWarnBytes or past evidenceWarnBranchless folders no branch has. It
// reads only local files and refs, never the forge, and deletes nothing: pruning is the user's call.
func evidenceWarning(cwd string, now time.Time) string {
	if cwd == "" {
		return ""
	}
	common, err := commonDir(cwd)
	if err != nil {
		return ""
	}
	shown := filepath.Join(common, "bushi", "evidence-warned")
	if info, err := os.Stat(shown); err == nil && now.Sub(info.ModTime()) < evidenceWarnEvery {
		return ""
	}
	root := filepath.Join(common, "bushi", "evidence")
	dirs, err := os.ReadDir(root)
	if err != nil {
		return ""
	}
	var size int64
	// WalkDir does not follow symlinks, so a link out of the folder adds nothing.
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
		}
		return nil
	})
	refs, err := gitOutput(cwd, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes")
	if err != nil {
		return ""
	}
	live := map[string]bool{}
	for _, ref := range strings.Fields(refs) {
		name, local := strings.CutPrefix(ref, "refs/heads/")
		if parts := strings.SplitN(ref, "/", 4); !local && len(parts) == 4 {
			name = parts[3]
		}
		live[strings.ReplaceAll(name, "/", "-")] = true
	}
	folders, branchless := 0, 0
	for _, d := range dirs {
		if d.IsDir() {
			folders++
			if !live[d.Name()] {
				branchless++
			}
		}
	}
	if size <= evidenceWarnBytes && branchless <= evidenceWarnBranchless {
		return ""
	}
	if err := os.WriteFile(shown, []byte(now.UTC().Format(time.RFC3339)+"\n"), 0o644); err != nil {
		return ""
	}
	return fmt.Sprintf("Bushi: %d MB of check evidence in this repository; %d of %d branch folders have no local branch. Run \"bushi evidence prune\" to list what can go; it deletes nothing without --yes.", size>>20, branchless, folders)
}
