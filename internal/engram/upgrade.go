package engram

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/selfupdate"
)

// Upgraded reports bushi upgrade's Engram step; Notes are warnings, since an Engram failure never fails the upgrade.
type Upgraded struct {
	From, To string
	Notes    []string
}

// Upgrade brings the first engram on PATH to its latest version, whoever installed it, and never
// installs one. It warns about engrams that PATH shadows.
func Upgrade(ctx context.Context, d Deps) Upgraded {
	b := Detect(ctx, d.Run, d.LookPath)
	if b.Status == Missing {
		return Upgraded{}
	}
	u := Upgraded{From: b.Version, To: b.Version, Notes: shadowed(b.Path, d.PathEnv)}
	resolved, err := filepath.EvalSymlinks(b.Path)
	if err != nil {
		resolved = b.Path
	}
	i := strings.Index(resolved, "/Cellar/engram/")
	if i < 0 {
		u.Notes = append(u.Notes, fmt.Sprintf("engram at %s was not installed with brew; upgrade it with the tool that installed it", resolved))
		return u
	}
	brew := filepath.Join(resolved[:i], "bin", "brew")
	if _, err := os.Stat(brew); err != nil {
		if brew, err = d.LookPath("brew"); err != nil {
			u.Notes = append(u.Notes, "engram was installed with brew, but brew is not on PATH: run brew upgrade "+Formula)
			return u
		}
	}
	return upgradeBrew(ctx, d, brew, u)
}

func upgradeBrew(ctx context.Context, d Deps, brew string, u Upgraded) Upgraded {
	target, err := selfupdate.BrewTarget(ctx, d.Run, brew, Formula)
	if err != nil {
		u.Notes = append(u.Notes, fmt.Sprintf("could not read brew's engram version (%v); engram left at %s", err, u.From))
		return u
	}
	if cur, ok := selfupdate.ParseVersion(u.From); ok && !cur.Less(target) {
		return u
	}
	if _, err := d.Run(ctx, []string{brew, "upgrade", Formula}, brewTimeout); err != nil {
		u.Notes = append(u.Notes, fmt.Sprintf("brew upgrade %s failed (%v); engram left at %s", Formula, err, u.From))
		return u
	}
	after := Detect(ctx, d.Run, d.LookPath)
	u.To = after.Version
	if v, ok := selfupdate.ParseVersion(after.Version); !ok || v.Less(target) {
		u.Notes = append(u.Notes, fmt.Sprintf("engram is still %s after brew upgrade, below brew's %s; it may be pinned (brew unpin engram)", after.Version, target))
	}
	return u
}

// shadowed lists the other engram executables on PATH, which never run while first comes before them.
func shadowed(first, pathEnv string) []string {
	firstInfo, err := os.Stat(first)
	if err != nil {
		return nil
	}
	var notes []string
	seen := []os.FileInfo{firstInfo}
	for _, dir := range filepath.SplitList(pathEnv) {
		p := filepath.Join(dir, "engram")
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		dup := false
		for _, s := range seen {
			dup = dup || os.SameFile(s, info)
		}
		if dup {
			continue
		}
		seen = append(seen, info)
		notes = append(notes, fmt.Sprintf("another engram at %s is shadowed by %s on PATH", p, first))
	}
	return notes
}
