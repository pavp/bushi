package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/release"
)

// Repo is where bushi releases live; its release pages need no GitHub API call and no token.
const Repo = "https://github.com/pavp/bushi"

// ErrUnknown means the latest release could not be determined (offline or rate limited), not that it failed.
var ErrUnknown = errors.New("could not verify the latest release")

type Version struct{ Major, Minor, Patch int }

// ParseVersion accepts only a clean X.Y.Z, with or without a leading v.
func ParseVersion(s string) (Version, bool) {
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) != 3 {
		return Version{}, false
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || p != strconv.Itoa(v) {
			return Version{}, false
		}
		n[i] = v
	}
	return Version{n[0], n[1], n[2]}, true
}

func (v Version) Less(o Version) bool {
	if v.Major != o.Major {
		return v.Major < o.Major
	}
	if v.Minor != o.Minor {
		return v.Minor < o.Minor
	}
	return v.Patch < o.Patch
}

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// LatestTag reads the tag from the releases/latest redirect.
func LatestTag(ctx context.Context, client *http.Client, repo string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, repo+"/releases/latest", nil)
	if err != nil {
		return "", err
	}
	noFollow := *client
	noFollow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := noFollow.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnknown, err)
	}
	resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return "", fmt.Errorf("%w: %s", ErrUnknown, resp.Status)
	case resp.StatusCode < 300 || resp.StatusCode >= 400:
		return "", fmt.Errorf("%s/releases/latest: %s, want a redirect to the latest release", repo, resp.Status)
	}
	loc := strings.TrimSuffix(resp.Header.Get("Location"), "/")
	if strings.HasSuffix(loc, "/releases") {
		return "", fmt.Errorf("no release of %s is published yet", repo)
	}
	tag := loc[strings.LastIndex(loc, "/")+1:]
	if _, ok := ParseVersion(tag); !ok || !strings.HasPrefix(tag, "v") {
		return "", fmt.Errorf("latest release tag %q is not vX.Y.Z", tag)
	}
	return tag, nil
}

// Download fetches the bushi archive of tag for one platform and returns the binary,
// refusing it unless checksums.txt of the same tag lists its exact name with a matching sha256.
func Download(ctx context.Context, client *http.Client, repo, tag, goos, goarch string) ([]byte, error) {
	base := repo + "/releases/download/" + tag + "/"
	name := fmt.Sprintf("bushi_%s_%s_%s.tar.gz", strings.TrimPrefix(tag, "v"), goos, goarch)
	sums, err := release.Fetch(ctx, client, base+"checksums.txt")
	if err != nil {
		return nil, err
	}
	archive, err := release.Fetch(ctx, client, base+name)
	if err != nil {
		return nil, err
	}
	if err := release.VerifyChecksum(sums, name, archive); err != nil {
		return nil, err
	}
	return release.Extract(archive, "bushi")
}
