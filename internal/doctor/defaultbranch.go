package doctor

import (
	"fmt"
	"os/exec"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/taskdoc"
)

const askOriginTimeout = 5 * time.Second

// defaultBranchFindings compares the default branch Bushi takes in dir's repository with the one origin names now; a
// directory without an origin has no finding.
func defaultBranchFindings(dir string) []check.Finding {
	if exec.Command("git", "-C", dir, "remote", "get-url", "origin").Run() != nil {
		return nil
	}
	f := check.Finding{ID: "default-branch", Level: check.OK, Consumers: doctorOnly}
	def := taskdoc.DefaultBranch(dir)
	remote, err := taskdoc.RemoteDefaultBranch(dir, askOriginTimeout)
	switch {
	case err != nil:
		f.Message = fmt.Sprintf("not checked: %v", err)
	case remote == def:
		f.Message = def + " is origin's default branch"
	default:
		f.Level, f.Remedy = check.Warn, "git fetch origin && git remote set-head origin -a"
		f.Message = fmt.Sprintf("origin's default branch is %s, but Bushi takes %s", remote, def)
		if def == "" {
			f.Message = fmt.Sprintf("origin's default branch is %s, but this repository does not say so", remote)
		}
	}
	return []check.Finding{f}
}
