package engram

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/pavp/bushi/internal/selfupdate"
)

// Upgraded reports bushi upgrade's Engram step; Notes are warnings, since an Engram failure never fails the upgrade.
type Upgraded struct {
	From, To string
	Notes    []string
	// Current is set only when engram was confirmed at its target, never after a failed step.
	Current bool
	// Replaced is set when a release binary was swapped; its hash goes to the global record only when Bushi owns it.
	Replaced *ReplacedBinary
}

type ReplacedBinary struct{ Path, Hash string }

// Upgrade brings the first engram on PATH, else the one Bushi downloaded into binDir, to its latest
// version, whoever installed it, and never installs one. It warns about engrams that PATH shadows and
// about a running server left on another version, since nothing restarts it.
func Upgrade(ctx context.Context, d Deps, binDir string) Upgraded {
	u := upgrade(ctx, d, binDir)
	if d.Server != nil && u.To != "" {
		if n := d.Server.StaleNote(ctx, u.To); n != "" {
			u.Notes = append(u.Notes, n)
		}
	}
	return u
}

func upgrade(ctx context.Context, d Deps, binDir string) Upgraded {
	b := Detect(ctx, d.Run, d.LookPath)
	if b.Status == Missing && binDir != "" {
		if dl, ok := Downloaded(ctx, d.Run, binDir); ok {
			b = dl
		}
	}
	if b.Status == Missing {
		return Upgraded{}
	}
	u := Upgraded{From: b.Version, To: b.Version, Notes: shadowed(b.Path, d.PathEnv)}
	if b.Status == Unknown {
		u.Notes = append(u.Notes, fmt.Sprintf("could not read the engram version at %s (%s); upgrade it with the tool that installed it", b.Path, b.Detail))
		return u
	}
	resolved, err := filepath.EvalSymlinks(b.Path)
	if err != nil {
		resolved = b.Path
	}
	i := strings.Index(resolved, "/Cellar/engram/")
	if i < 0 {
		if userOwnedFile(resolved) {
			return upgradeRelease(ctx, d, resolved, u)
		}
		u.Notes = append(u.Notes, fmt.Sprintf("engram at %s is not a file Bushi can replace; upgrade it with the tool that installed it", resolved))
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
		// brew update touches every tap, so it runs only when GitHub shows a release brew's formula lacks.
		latest, newer := newerRelease(ctx, d, target)
		if !newer {
			u.Current = true
			return u
		}
		if target, err = selfupdate.BrewRefresh(ctx, d.Run, brew, Formula); err != nil {
			u.Notes = append(u.Notes, fmt.Sprintf("%v; engram left at %s", err, u.From))
			return u
		}
		if !cur.Less(target) {
			u.Notes = append(u.Notes, fmt.Sprintf("GitHub has engram %s, but brew still offers %s after brew update: the tap lags the release, so engram stays at %s", latest, target, u.From))
			u.Current = true
			return u
		}
	}
	if _, err := d.Run(ctx, []string{brew, "upgrade", Formula}, brewTimeout); err != nil {
		u.Notes = append(u.Notes, fmt.Sprintf("brew upgrade %s failed (%v); engram left at %s", Formula, err, u.From))
		return u
	}
	after := Detect(ctx, d.Run, d.LookPath)
	u.To = after.Version
	if v, ok := selfupdate.ParseVersion(after.Version); !ok || v.Less(target) {
		u.Notes = append(u.Notes, fmt.Sprintf("engram is still %s after brew upgrade, below brew's %s; it may be pinned (brew unpin engram)", after.Version, target))
		return u
	}
	u.Current = true
	return u
}

// releaseCheckTimeout bounds newerRelease's GitHub lookup; a hanging network must not stall bushi upgrade.
var releaseCheckTimeout = 10 * time.Second

// newerRelease returns engram's latest GitHub release when it is above v; no answer counts as no.
func newerRelease(ctx context.Context, d Deps, v selfupdate.Version) (selfupdate.Version, bool) {
	ctx, cancel := context.WithTimeout(ctx, releaseCheckTimeout)
	defer cancel()
	rel, err := latestRelease(ctx, d)
	if err != nil {
		return selfupdate.Version{}, false
	}
	latest, ok := selfupdate.ParseVersion(rel.Tag)
	return latest, ok && v.Less(latest)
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

func userOwnedFile(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// upgradeRelease swaps a release binary for the latest release; the old file stays until the staged
// one reports the target version.
func upgradeRelease(ctx context.Context, d Deps, path string, u Upgraded) Upgraded {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	rel, err := latestRelease(ctx, d)
	if err != nil {
		u.Notes = append(u.Notes, fmt.Sprintf("could not download the latest engram (%v); engram left at %s", err, u.From))
		return u
	}
	target, ok := selfupdate.ParseVersion(rel.Tag)
	if !ok || !strings.HasPrefix(rel.Tag, "v") {
		u.Notes = append(u.Notes, fmt.Sprintf("latest engram tag %q is not vX.Y.Z; engram left at %s", rel.Tag, u.From))
		return u
	}
	if cur, ok := selfupdate.ParseVersion(u.From); ok && !cur.Less(target) {
		u.Current = true
		return u
	}
	bin, err := releaseBinary(ctx, d, rel)
	if err != nil {
		u.Notes = append(u.Notes, fmt.Sprintf("could not download the latest engram (%v); engram left at %s", err, u.From))
		return u
	}
	err = selfupdate.Replace(path, bin, func(staged string) error {
		got := Detect(ctx, d.Run, func(string) (string, error) { return staged, nil })
		if got.Version != target.String() {
			return fmt.Errorf("it reports %q, not %s", got.Version, target)
		}
		return nil
	})
	if err != nil {
		u.Notes = append(u.Notes, fmt.Sprintf("engram upgrade to %s failed (%v); engram left at %s", target, err, u.From))
		return u
	}
	u.To, u.Current, u.Replaced = target.String(), true, &ReplacedBinary{Path: path, Hash: hashOf(bin)}
	return u
}
