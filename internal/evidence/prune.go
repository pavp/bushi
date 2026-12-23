package evidence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/taskdoc"
)

// PruneEntry is one branch folder of the evidence store and what prune does with it.
type PruneEntry struct {
	Name, Path, Reason string
	// Size is the whole folder; Freed is what prune deletes from it: all of it, or its media and scratch.
	Size, Freed     int64
	Remove, Refused bool
	// Targets are the media files and scratch folders to delete, relative to Path; empty when the whole folder goes.
	Targets        []string
	Media, Scratch int
}

// PruneReport lists every branch folder under Root, the repository's <git common dir>/bushi/evidence. With All,
// a removable folder goes whole; without it, only its media and scratch/ folders go and its text stays.
type PruneReport struct {
	Root    string
	All     bool
	Entries []PruneEntry
	// Forge says whether pull request states were read, or why not.
	Forge string
}

// pullRequest is one pull request as gh pr list reports it.
type pullRequest struct {
	Number            int    `json:"number"`
	State             string `json:"state"` // OPEN, CLOSED or MERGED
	HeadRefName       string `json:"headRefName"`
	HeadRefOid        string `json:"headRefOid"`
	IsCrossRepository bool   `json:"isCrossRepository"`
}

// forgePRs lists the repository's pull requests; tests replace it so they never reach the network.
var forgePRs = ghPRs

// ghPRs asks gh, read-only and under a short timeout, for the pull requests of repo's forge.
func ghPRs(repo string) ([]pullRequest, error) {
	if remotes, err := gitOut(repo, "remote"); err != nil || remotes == "" {
		return nil, errors.New("no git remote")
	}
	gh, err := exec.LookPath("gh")
	if err != nil {
		return nil, errors.New("gh not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, gh, "pr", "list", "--state", "all", "--limit", "1000",
		"--json", "number,state,headRefName,headRefOid,isCrossRepository")
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, errors.New("gh pr list timed out")
	}
	if err != nil {
		return nil, fmt.Errorf("gh pr list: %w", err)
	}
	var prs []pullRequest
	if err := json.Unmarshal(out, &prs); err != nil {
		return nil, fmt.Errorf("gh pr list: %w", err)
	}
	return prs, nil
}

// folderPRs maps folder names to one pull request each: an open one when there is one, else the newest.
// Pull requests from forks are left out, since their branch names say nothing about this repository's.
func folderPRs(prs []pullRequest) map[string]*pullRequest {
	m := map[string]*pullRequest{}
	for i := range prs {
		pr := &prs[i]
		if pr.IsCrossRepository {
			continue
		}
		folder := strings.ReplaceAll(pr.HeadRefName, "/", "-")
		if old := m[folder]; old == nil || old.State != "OPEN" && (pr.State == "OPEN" || pr.Number > old.Number) {
			m[folder] = pr
		}
	}
	return m
}

var mediaExt = []string{".png", ".jpg", ".jpeg", ".webm", ".mp4", ".gif"}

// branchRefs is what git knows of the branches that share one folder name.
type branchRefs struct {
	names   []string
	shas    []string
	merged  bool // every local and remote-tracking ref of every name is merged into the default branch
	noOwn   bool // some ref sits in the default branch's first-parent history: no commits of its own, so merged says nothing
	inTree  string
	current bool
}

// PlanPrune decides, without deleting, which evidence folders of repo may go: a branch folder whose pull
// request the forge reports merged (closed without merging too with closed), whose branches are all merged
// into the default branch, or one no local or remote-tracking branch maps to whose newest file is older than
// olderThanDays. A branch with an open pull request, and everything else, is kept; without the forge, git and
// age decide alone. A symlink, at the folder or inside it, is refused, never followed.
func PlanPrune(repo string, olderThanDays int, all, closed bool, now time.Time) (PruneReport, error) {
	return planPrune(repo, olderThanDays, all, closed, now, forgePRs)
}

// PlanPruneOffline plans as PlanPrune without --all or --closed and never asks the forge: git and age decide,
// so a squash-merged branch is kept and a gone branch whose pull request is still open may be counted.
func PlanPruneOffline(repo string, olderThanDays int, now time.Time) (PruneReport, error) {
	return planPrune(repo, olderThanDays, false, false, now, nil)
}

// planPrune is PlanPrune reading pull requests from forge, or none when forge is nil.
func planPrune(repo string, olderThanDays int, all, closed bool, now time.Time, forge func(string) ([]pullRequest, error)) (PruneReport, error) {
	common, err := gitOut(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return PruneReport{}, fmt.Errorf("%s is not in a git repository", repo)
	}
	if common, err = filepath.EvalSymlinks(common); err != nil {
		return PruneReport{}, err
	}
	r := PruneReport{Root: filepath.Join(common, "bushi", "evidence"), All: all}
	for _, p := range []string{filepath.Dir(r.Root), r.Root} {
		info, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return r, nil
		}
		if err != nil {
			return r, err
		}
		if info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() {
			return r, fmt.Errorf("refusing %s: a symlink or not a folder", p)
		}
	}
	dirs, err := os.ReadDir(r.Root)
	if err != nil {
		return r, err
	}
	def, defRef, branches, err := liveBranches(repo)
	if err != nil {
		return r, err
	}
	var prs map[string]*pullRequest
	switch {
	case len(dirs) == 0:
	case forge == nil:
		r.Forge = "not read (offline); git and age decide"
	default:
		list, err := forge(repo)
		if err != nil {
			r.Forge = fmt.Sprintf("not read (%v); git and age decide", err)
		} else {
			prs = folderPRs(list)
			r.Forge = fmt.Sprintf("read from gh, %d pull requests", len(list))
		}
	}
	limit := time.Duration(olderThanDays) * 24 * time.Hour
	for _, d := range dirs {
		e := PruneEntry{Name: d.Name(), Path: filepath.Join(r.Root, d.Name())}
		r.Entries = append(r.Entries, e)
		ep := &r.Entries[len(r.Entries)-1]
		if d.Type()&fs.ModeSymlink != 0 {
			ep.Refused, ep.Reason = true, "symlink, not followed"
			continue
		}
		if !d.IsDir() {
			ep.Reason = "not a folder"
			continue
		}
		s, err := scan(ep.Path)
		ep.Size = s.size
		switch {
		case err != nil:
			ep.Reason = "unreadable: " + err.Error()
		case s.link != "":
			ep.Refused, ep.Reason = true, "holds a symlink, not followed: "+s.link
		default:
			ep.Remove, ep.Reason = decide(branches[d.Name()], prs[d.Name()], closed, def, defRef, now.Sub(s.newest), limit, olderThanDays)
		}
		switch {
		case !ep.Remove:
		case all:
			ep.Freed = s.size
		case len(s.targets) == 0:
			ep.Remove, ep.Reason = false, ep.Reason+"; no media or scratch left"
		default:
			ep.Freed, ep.Targets, ep.Media, ep.Scratch = s.freed, s.targets, s.media, s.scratch
		}
	}
	return r, nil
}

func decide(b *branchRefs, pr *pullRequest, closed bool, def, defRef string, age, limit time.Duration, days int) (bool, string) {
	var names string
	if b != nil {
		names = strings.Join(b.names, ", ")
		switch {
		case b.current:
			return false, "current branch " + names
		case b.inTree != "":
			return false, "checked out in worktree " + b.inTree
		case slices.Contains(b.names, def):
			return false, "default branch " + def
		}
	}
	if pr != nil {
		n := fmt.Sprintf("PR #%d", pr.Number)
		switch {
		case pr.State == "OPEN":
			return false, n + " open"
		case b != nil && b.merged && defRef != "" && !b.noOwn:
			// git knows it merged: the git reason below
		case b != nil && slices.ContainsFunc(b.shas, func(s string) bool { return s != pr.HeadRefOid }):
			return false, fmt.Sprintf("%s is not at the head of %s", names, n)
		case pr.State == "MERGED":
			return true, n + " merged"
		case closed:
			return true, n + " closed without merging"
		default:
			return false, n + " closed without merging; --closed removes it"
		}
	}
	if b == nil {
		ago := fmt.Sprintf("branch gone, last written %d days ago", int(age.Hours()/24))
		if age > limit {
			return true, fmt.Sprintf("%s (older than %d days)", ago, days)
		}
		return false, fmt.Sprintf("%s (not older than %d days)", ago, days)
	}
	short := strings.TrimPrefix(strings.TrimPrefix(defRef, "refs/heads/"), "refs/remotes/")
	switch {
	case def == "":
		return false, "merge state unknown: the default branch is unknown, name it with git remote set-head origin -a or git config init.defaultBranch <branch>"
	case defRef == "":
		return false, fmt.Sprintf("merge state unknown: neither %s nor origin/%s exists", def, def)
	case b.noOwn:
		return false, fmt.Sprintf("%s has no commits beyond %s", names, short)
	case b.merged:
		return true, fmt.Sprintf("%s merged into %s", names, short)
	}
	return false, fmt.Sprintf("%s not merged into %s", names, short)
}

// liveBranches maps folder names to the local and remote-tracking branches that turn into them, with the
// default branch's name and the ref merges are checked against: the local one, else origin's, else none.
func liveBranches(repo string) (string, string, map[string]*branchRefs, error) {
	def := taskdoc.DefaultBranch(repo)
	defRef := ""
	for _, ref := range []string{"refs/heads/" + def, "refs/remotes/origin/" + def} {
		if _, err := gitOut(repo, "rev-parse", "--verify", "--quiet", ref); err == nil {
			defRef = ref
			break
		}
	}
	refs, err := gitOut(repo, "for-each-ref", "--format=%(refname)%09%(objectname)", "refs/heads", "refs/remotes")
	if err != nil {
		return "", "", nil, fmt.Errorf("listing branches: %w", err)
	}
	merged, firstParent := map[string]bool{}, map[string]bool{}
	if defRef != "" {
		out, err := gitOut(repo, "for-each-ref", "--merged="+defRef, "--format=%(refname)", "refs/heads", "refs/remotes")
		if err != nil {
			return "", "", nil, fmt.Errorf("listing merged branches: %w", err)
		}
		for _, ref := range strings.Fields(out) {
			merged[ref] = true
		}
		out, err = gitOut(repo, "rev-list", "--first-parent", defRef)
		if err != nil {
			return "", "", nil, fmt.Errorf("listing %s history: %w", defRef, err)
		}
		for _, sha := range strings.Fields(out) {
			firstParent[sha] = true
		}
	}
	branches := map[string]*branchRefs{}
	for _, line := range strings.Split(refs, "\n") {
		ref, sha, ok := strings.Cut(line, "\t")
		name, local := strings.CutPrefix(ref, "refs/heads/")
		if !local {
			// refs/remotes/<remote>/<branch>
			parts := strings.SplitN(ref, "/", 4)
			if len(parts) < 4 || parts[3] == "HEAD" {
				continue
			}
			name = parts[3]
		}
		if !ok || name == "" {
			continue
		}
		folder := strings.ReplaceAll(name, "/", "-")
		b := branches[folder]
		if b == nil {
			b = &branchRefs{merged: true}
			branches[folder] = b
		}
		if !slices.Contains(b.names, name) {
			b.names = append(b.names, name)
		}
		b.shas = append(b.shas, sha)
		b.merged = b.merged && merged[ref]
		b.noOwn = b.noOwn || firstParent[sha]
	}
	current, _ := gitOut(repo, "symbolic-ref", "--quiet", "--short", "HEAD")
	trees, err := gitOut(repo, "worktree", "list", "--porcelain")
	if err != nil {
		return "", "", nil, fmt.Errorf("listing worktrees: %w", err)
	}
	tree := ""
	for _, line := range strings.Split(trees, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			tree = p
		}
		if name, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
			if b := branches[strings.ReplaceAll(name, "/", "-")]; b != nil {
				b.inTree = tree
			}
		}
	}
	if b := branches[strings.ReplaceAll(current, "/", "-")]; current != "" && b != nil {
		b.current = true
	}
	return def, defRef, branches, nil
}

type scanned struct {
	size, freed    int64
	newest         time.Time
	link           string
	targets        []string // media files and scratch/ folders, relative to the scanned folder
	media, scratch int
}

// scan sums the regular files under dir, finds the newest modification time and the media and scratch/
// folders prune may delete, stopping at the first symlink.
func scan(dir string) (s scanned, err error) {
	inScratch := func(rel string) bool {
		return slices.ContainsFunc(s.targets, func(t string) bool {
			return filepath.Base(t) == "scratch" && strings.HasPrefix(rel, t+string(filepath.Separator))
		})
	}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			s.link = p
			return filepath.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.ModTime().After(s.newest) {
			s.newest = info.ModTime()
		}
		rel, _ := filepath.Rel(dir, p)
		switch {
		case d.IsDir() && d.Name() == "scratch" && rel != "." && !inScratch(rel):
			s.targets = append(s.targets, rel)
			s.scratch++
		case !info.Mode().IsRegular():
		case inScratch(rel):
			s.size += info.Size()
			s.freed += info.Size()
		case slices.Contains(mediaExt, strings.ToLower(filepath.Ext(p))):
			s.size += info.Size()
			s.freed += info.Size()
			s.targets = append(s.targets, rel)
			s.media++
		default:
			s.size += info.Size()
		}
		return nil
	})
	return s, err
}

// Delete removes what the plan marked: each removable folder whole with All, else its media and scratch,
// checking again that the folder is a real folder directly under Root and that no path to delete is a symlink.
func (r PruneReport) Delete() error {
	var errs []error
	for _, e := range r.Entries {
		if !e.Remove {
			continue
		}
		if err := realDir(e.Path, r.Root); err != nil {
			errs = append(errs, err)
			continue
		}
		if r.All {
			errs = append(errs, os.RemoveAll(e.Path))
			continue
		}
		for _, t := range e.Targets {
			p := filepath.Join(e.Path, t)
			info, err := os.Lstat(p)
			switch {
			case errors.Is(err, fs.ErrNotExist):
				continue
			case err != nil:
			case !strings.HasPrefix(p, e.Path+string(filepath.Separator)) || info.Mode()&fs.ModeSymlink != 0:
				err = fmt.Errorf("refusing %s: a symlink or outside %s", p, e.Path)
			case info.IsDir():
				err = os.RemoveAll(p)
			default:
				err = os.Remove(p)
			}
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// realDir checks that path is a folder directly under root, not a symlink.
func realDir(path, root string) error {
	info, err := os.Lstat(path)
	if err == nil && (filepath.Dir(path) != root || info.Mode()&fs.ModeSymlink != 0 || !info.IsDir()) {
		err = fmt.Errorf("refusing %s: not a folder directly under %s", path, root)
	}
	return err
}
