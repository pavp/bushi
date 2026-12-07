package taskdoc

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// ArchiveDecision says whether a task document can be archived and why; a refusal's Next is the
// step that would change the answer.
type ArchiveDecision struct {
	Archivable bool
	Reason     string
	Next       string
}

var shaValue = regexp.MustCompile(`[0-9a-f]{7,40}`)

// CanArchive decides from the document alone and the repository's state; it moves and writes nothing.
// The document need not be valid: only its frontmatter, task lines and the commits they cite are read.
// A dropped document skips the open-work and merge rules but still keeps to the worktree rule.
func CanArchive(repo, path string, dropped bool) (ArchiveDecision, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return ArchiveDecision{}, err
	}
	branch, base := FrontmatterValue(src, "branch"), FrontmatterValue(src, "base")
	if !dropped {
		var open []string
		for _, t := range Tasks(src) {
			if !t.Done {
				open = append(open, t.ID)
			}
		}
		if len(open) > 0 {
			return refuse(fmt.Sprintf("%s still open ([ ] or [?])", strings.Join(open, ", ")),
				"finish them, or mark one [-] with a Log entry saying why if it was dropped, then try again"), nil
		}
		if len(citedCommits(src)) == 0 {
			return refuse("no task cites a commit, so nothing shows the work reached the base",
				"close a task with Commit <sha>., or archive it as dropped if the work was abandoned"), nil
		}
	}
	other, where, err := checkedOutElsewhere(repo, branch)
	if err != nil {
		return ArchiveDecision{}, err
	}
	if other != "" {
		return refuse(fmt.Sprintf("branch %s is checked out in another worktree, %s", other, where),
			fmt.Sprintf("switch that worktree to another branch or remove it (git worktree remove %s), then try again", where)), nil
	}
	if dropped {
		return ArchiveDecision{Archivable: true, Reason: "dropped: it is archived without a merge"}, nil
	}
	return decideMerged(repo, branch, base, citedCommits(src)), nil
}

func refuse(reason, next string) ArchiveDecision {
	return ArchiveDecision{Reason: reason, Next: next}
}

// decideMerged checks that each cited commit is in the base's history; a commit that is not may still
// have landed through a squash merge, which only the forge can say. The branch tip is never consulted:
// a branch with no commits of its own sits in the base's history without any work having merged.
func decideMerged(repo, branch, base string, cited []string) ArchiveDecision {
	ref, ok := resolveBase(repo, base)
	if !ok {
		return refuse(fmt.Sprintf("the base branch %q and the default branch were not found", base),
			"fetch the base branch (git fetch origin), then try again")
	}
	var unmerged []string
	for _, sha := range cited {
		if err := exec.Command("git", "-C", repo, "merge-base", "--is-ancestor", sha, ref).Run(); err != nil {
			unmerged = append(unmerged, sha)
		}
	}
	short := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/remotes/")
	if len(unmerged) == 0 {
		return ArchiveDecision{Archivable: true, Reason: fmt.Sprintf("every cited commit is in %s", short)}
	}
	list := strings.Join(unmerged, ", ")
	if _, err := exec.LookPath("gh"); err != nil {
		return refuse(fmt.Sprintf("commits %s are not in %s, and gh is not installed to tell whether a squash merge landed them", list, short),
			"merge the pull request and update the base branch (git fetch origin), or install gh and try again")
	}
	branches, err := ownedBranches(repo, branch)
	if err != nil {
		return refuse(fmt.Sprintf("commits %s are not in %s and the branches could not be listed: %v", list, short, err),
			"try again from the repository")
	}
	number, err := mergedPullRequest(repo, branches)
	switch {
	case err != nil:
		return refuse(fmt.Sprintf("commits %s are not in %s and gh gave no answer about a squash merge: %v", list, short, err),
			"sign in to gh (gh auth login) or update the base branch (git fetch origin), then try again")
	case number == 0:
		return refuse(fmt.Sprintf("commits %s are not in %s and gh reports no merged pull request for %s", list, short, strings.Join(branches, ", ")),
			"merge the pull request, then try again; if the work was abandoned, archive it as dropped")
	}
	return ArchiveDecision{Archivable: true, Reason: fmt.Sprintf("commits %s are not in %s, but pull request #%d was merged (squash)", list, short, number)}
}

// resolveBase is the base branch as the local branch, else origin's, else the default branch the same
// way when the base is gone.
func resolveBase(repo, base string) (string, bool) {
	for _, name := range []string{base, DefaultBranch(repo)} {
		if name == "" {
			continue
		}
		for _, ref := range []string{"refs/heads/" + name, "refs/remotes/origin/" + name} {
			if _, err := git(repo, "rev-parse", "--verify", "--quiet", ref); err == nil {
				return ref, true
			}
		}
	}
	return "", false
}

// citedCommits are the shas of every "Commit <sha>" on a task line, in document order, once each.
func citedCommits(src []byte) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range strings.Split(string(src), "\n") {
		m := taskLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		for _, list := range commitList.FindAllString(m[5], -1) {
			for _, sha := range shaValue.FindAllString(list, -1) {
				if !seen[sha] {
					seen[sha] = true
					out = append(out, sha)
				}
			}
		}
	}
	return out
}

// ownedBranches are the local branches the document at feature covers; the feature branch is listed
// even when it is gone locally, since a squash merge is looked up by name.
func ownedBranches(repo, feature string) ([]string, error) {
	if feature == "" {
		return nil, nil
	}
	out, err := git(repo, "for-each-ref", "--format=%(refname:short)", "refs/heads")
	if err != nil {
		return nil, err
	}
	owned := []string{feature}
	for _, b := range strings.Split(out, "\n") {
		if b != feature && Owns(feature, b) {
			owned = append(owned, b)
		}
	}
	return owned, nil
}

// checkedOutElsewhere names an owned branch checked out in a worktree other than repo's own, and its path.
func checkedOutElsewhere(repo, feature string) (branch, dir string, err error) {
	if feature == "" {
		return "", "", nil
	}
	top, err := git(repo, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", err
	}
	list, err := git(repo, "worktree", "list", "--porcelain")
	if err != nil {
		return "", "", err
	}
	here := realPath(top)
	var wt string
	for _, l := range strings.Split(list, "\n") {
		if v, ok := strings.CutPrefix(l, "worktree "); ok {
			wt = v
		} else if v, ok := strings.CutPrefix(l, "branch refs/heads/"); ok && Owns(feature, v) && realPath(wt) != here {
			return v, wt, nil
		}
	}
	return "", "", nil
}

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// mergedPullRequest asks gh, read-only and under a short timeout, for a merged pull request of one
// of the branches; 0 means none. Any branch gh could not answer for is an error unless another
// branch had a merged one.
func mergedPullRequest(repo string, branches []string) (int, error) {
	var failed error
	for _, b := range branches {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		cmd := exec.CommandContext(ctx, "gh", "pr", "list", "--head="+b, "--state", "merged", "--json", "number,isCrossRepository")
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
		out, err := cmd.Output()
		cancel()
		if err != nil {
			failed = fmt.Errorf("gh pr list for %s: %w", b, err)
			continue
		}
		var prs []struct {
			Number            int  `json:"number"`
			IsCrossRepository bool `json:"isCrossRepository"`
		}
		if err := json.Unmarshal(out, &prs); err != nil {
			failed = fmt.Errorf("gh pr list for %s: %w", b, err)
			continue
		}
		for _, pr := range prs {
			// A fork's branch of the same name says nothing about this repository's.
			if !pr.IsCrossRepository {
				return pr.Number, nil
			}
		}
	}
	return 0, failed
}
