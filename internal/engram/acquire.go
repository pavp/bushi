package engram

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/release"
)

const (
	Formula       = "gentleman-programming/tap/engram"
	LatestRelease = "https://api.github.com/repos/Gentleman-Programming/engram/releases/latest"
	Repo          = "https://github.com/Gentleman-Programming/engram"

	brewTimeout     = 10 * time.Minute
	downloadTimeout = 2 * time.Minute
)

// Deps are the outside world Acquire touches; a zero Run means Engram steps are off (tests, embedding).
type Deps struct {
	Run        execrun.Runner
	LookPath   func(string) (string, error)
	HTTP       *http.Client
	ReleaseURL string
	GOOS       string
	GOARCH     string
	PathEnv    string
	// ModeFile is Engram's protocol-mode file; empty skips restoring the mode on uninstall.
	ModeFile string
	// Repo is engram's GitHub repository, whose latest-release redirect names the newest tag.
	Repo string
	// Server is the running Engram server whose version is compared with the CLI; nil skips the check.
	Server *Server
}

type Acquired struct {
	Binary Binary
	// Owned is what the global record keeps so uninstall can remove only a binary Bushi installed.
	Owned *globalrecord.EngramBinary
	Notes []string
}

// Acquire installs engram when it is missing: with brew when present, else from the latest release,
// refusing any archive whose checksum is missing or wrong.
func Acquire(ctx context.Context, d Deps, binDir string) (Acquired, error) {
	if brew, err := d.LookPath("brew"); err == nil {
		if _, err := d.Run(ctx, []string{brew, "install", Formula}, brewTimeout); err != nil {
			return Acquired{}, err
		}
		return Acquired{Binary: Detect(ctx, d.Run, d.LookPath), Owned: &globalrecord.EngramBinary{Method: globalrecord.MethodBrew, Formula: Formula}}, nil
	}
	path, hash, err := download(ctx, d, binDir)
	if err != nil {
		return Acquired{}, err
	}
	a := Acquired{
		Binary: Detect(ctx, d.Run, func(string) (string, error) { return path, nil }),
		Owned:  &globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: path, Hash: hash},
	}
	if !slices.ContainsFunc(filepath.SplitList(d.PathEnv), func(p string) bool { return filepath.Clean(p) == filepath.Clean(binDir) }) {
		a.Notes = append(a.Notes, fmt.Sprintf("%s is not on PATH; add it so Claude Code and the engram plugin find engram", binDir))
	}
	return a, nil
}

// BinDir is where Bushi downloads engram when brew is missing, under the global record directory.
func BinDir(recordDir string) string { return filepath.Join(recordDir, "bin") }

// Downloaded finds an engram an earlier run downloaded into binDir, which PATH may not include.
func Downloaded(ctx context.Context, run execrun.Runner, binDir string) (Binary, bool) {
	path := filepath.Join(binDir, "engram")
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return Binary{}, false
	}
	return Detect(ctx, run, func(string) (string, error) { return path, nil }), true
}

type releaseInfo struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// latestRelease reads the newest engram release's tag and assets, without downloading them.
func latestRelease(ctx context.Context, d Deps) (releaseInfo, error) {
	if d.GOOS != "darwin" && d.GOOS != "linux" {
		return releaseInfo{}, fmt.Errorf("no engram download for %s; install engram yourself", d.GOOS)
	}
	data, err := release.Fetch(ctx, d.HTTP, d.ReleaseURL)
	if err != nil {
		return releaseInfo{}, err
	}
	var rel releaseInfo
	if err := json.Unmarshal(data, &rel); err != nil {
		return releaseInfo{}, fmt.Errorf("unreadable engram release info: %v", err)
	}
	return rel, nil
}

// releaseBinary downloads rel's engram binary for this platform, refusing an archive whose checksum
// is missing or wrong.
func releaseBinary(ctx context.Context, d Deps, rel releaseInfo) ([]byte, error) {
	name := fmt.Sprintf("engram_%s_%s_%s.tar.gz", strings.TrimPrefix(rel.Tag, "v"), d.GOOS, d.GOARCH)
	urls := map[string]string{}
	for _, a := range rel.Assets {
		urls[a.Name] = a.URL
	}
	if urls[name] == "" || urls["checksums.txt"] == "" {
		return nil, fmt.Errorf("engram release %s has no %s with a checksum", rel.Tag, name)
	}
	sums, err := release.Fetch(ctx, d.HTTP, urls["checksums.txt"])
	if err != nil {
		return nil, err
	}
	archive, err := release.Fetch(ctx, d.HTTP, urls[name])
	if err != nil {
		return nil, err
	}
	if err := release.VerifyChecksum(sums, name, archive); err != nil {
		return nil, err
	}
	return release.Extract(archive, "engram")
}

func download(ctx context.Context, d Deps, binDir string) (path, hash string, err error) {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	rel, err := latestRelease(ctx, d)
	if err != nil {
		return "", "", err
	}
	bin, err := releaseBinary(ctx, d, rel)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", "", err
	}
	path = filepath.Join(binDir, "engram")
	tmp := path + ".new"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", "", err
	}
	if err := os.WriteFile(tmp, bin, 0o755); err != nil {
		os.Remove(tmp)
		return "", "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", "", err
	}
	return path, hashOf(bin), nil
}

func hashOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
