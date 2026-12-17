package engram

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/selfupdate"
)

// Newer returns the installed engram's version and its latest release when that release is newer and
// bushi upgrade could install it: a brew engram or a release binary the user owns. Offline, rate
// limited or without engram it reports nothing.
func Newer(ctx context.Context, d Deps) (from, to string, ok bool) {
	b := Detect(ctx, d.Run, d.LookPath)
	if b.Status != Current && b.Status != BelowFloor {
		return "", "", false
	}
	resolved, err := filepath.EvalSymlinks(b.Path)
	if err != nil {
		resolved = b.Path
	}
	if !strings.Contains(resolved, "/Cellar/engram/") && !userOwnedFile(resolved) {
		return "", "", false
	}
	ctx, cancel := context.WithTimeout(ctx, releaseCheckTimeout)
	defer cancel()
	tag, err := selfupdate.LatestTag(ctx, d.HTTP, d.Repo)
	if err != nil {
		return "", "", false
	}
	latest, okLatest := selfupdate.ParseVersion(tag)
	cur, okCur := selfupdate.ParseVersion(b.Version)
	if !okLatest || !okCur || !cur.Less(latest) {
		return "", "", false
	}
	return b.Version, latest.String(), true
}
