package evidence

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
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
}

var mediaExt = []string{".png", ".jpg", ".jpeg", ".webm", ".mp4", ".gif"}

// branchRefs is what git knows of the branches that share one folder name.
type branchRefs struct {
	names   []string
	merged  bool // every local and remote-tracking ref of every name is merged into the default branch
	atTip   bool // some ref sits on the default branch's tip: no commits of its own, so merged says nothing
	inTree  string
	current bool
}

// PlanPrune decides, without deleting, which evidence folders of repo may go: a branch folder whose branches
// are all merged into the default branch (git only, so a squash merge reads as unmerged), or one no local or
// remote-tracking branch maps to whose newest file is older than olderThanDays. Everything else is kept, and
// a symlink, at the folder or inside it, is refused, never followed.
func PlanPrune(repo string, olderThanDays int, all bool, now time.Time) (PruneReport, error) {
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
			ep.Remove, ep.Reason = decide(d.Name(), branches[d.Name()], def, defRef, now.Sub(s.newest), limit, olderThanDays)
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

func decide(folder string, b *branchRefs, def, defRef string, age, limit time.Duration, days int) (bool, string) {
	if b == nil {
		ago := fmt.Sprintf("branch gone, last written %d days ago", int(age.Hours()/24))
		if age > limit {
			return true, fmt.Sprintf("%s (older than %d days)", ago, days)
		}
		return false, fmt.Sprintf("%s (not older than %d days)", ago, days)
	}
	names := strings.Join(b.names, ", ")
	short := strings.TrimPrefix(strings.TrimPrefix(defRef, "refs/heads/"), "refs/remotes/")
	switch {
	case b.current:
		return false, "current branch " + names
	case b.inTree != "":
		return false, "checked out in worktree " + b.inTree
	case slices.Contains(b.names, def):
		return false, "default branch " + def
	case defRef == "":
		return false, fmt.Sprintf("merge state unknown: neither %s nor origin/%s exists", def, def)
	case b.atTip:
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
	merged, defTip := map[string]bool{}, ""
	if defRef != "" {
		out, err := gitOut(repo, "for-each-ref", "--merged="+defRef, "--format=%(refname)", "refs/heads", "refs/remotes")
		if err != nil {
			return "", "", nil, fmt.Errorf("listing merged branches: %w", err)
		}
		for _, ref := range strings.Fields(out) {
			merged[ref] = true
		}
		defTip, _ = gitOut(repo, "rev-parse", defRef)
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
		b.merged = b.merged && merged[ref]
		b.atTip = b.atTip || sha == defTip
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
