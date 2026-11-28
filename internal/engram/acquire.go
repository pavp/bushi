package engram

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
)

const (
	Formula       = "gentleman-programming/tap/engram"
	LatestRelease = "https://api.github.com/repos/Gentleman-Programming/engram/releases/latest"

	brewTimeout     = 10 * time.Minute
	downloadTimeout = 2 * time.Minute
	maxDownload     = 256 << 20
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

func download(ctx context.Context, d Deps, binDir string) (path, hash string, err error) {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	if d.GOOS != "darwin" && d.GOOS != "linux" {
		return "", "", fmt.Errorf("no engram download for %s; install engram yourself", d.GOOS)
	}
	data, err := fetch(ctx, d.HTTP, d.ReleaseURL)
	if err != nil {
		return "", "", err
	}
	var rel releaseInfo
	if err := json.Unmarshal(data, &rel); err != nil {
		return "", "", fmt.Errorf("unreadable engram release info: %v", err)
	}
	name := fmt.Sprintf("engram_%s_%s_%s.tar.gz", strings.TrimPrefix(rel.Tag, "v"), d.GOOS, d.GOARCH)
	urls := map[string]string{}
	for _, a := range rel.Assets {
		urls[a.Name] = a.URL
	}
	if urls[name] == "" || urls["checksums.txt"] == "" {
		return "", "", fmt.Errorf("engram release %s has no %s with a checksum", rel.Tag, name)
	}
	sums, err := fetch(ctx, d.HTTP, urls["checksums.txt"])
	if err != nil {
		return "", "", err
	}
	archive, err := fetch(ctx, d.HTTP, urls[name])
	if err != nil {
		return "", "", err
	}
	if err := verifyChecksum(sums, name, archive); err != nil {
		return "", "", err
	}
	bin, err := extract(archive)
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
	sum := sha256.Sum256(bin)
	return path, hex.EncodeToString(sum[:]), nil
}

func fetch(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDownload {
		return nil, fmt.Errorf("GET %s: larger than %d bytes", url, maxDownload)
	}
	return data, nil
}

func verifyChecksum(sums []byte, name string, archive []byte) error {
	got := sha256.Sum256(archive)
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 || strings.TrimPrefix(fields[1], "*") != name {
			continue
		}
		if !strings.EqualFold(fields[0], hex.EncodeToString(got[:])) {
			return fmt.Errorf("checksum mismatch for %s; nothing was installed", name)
		}
		return nil
	}
	return fmt.Errorf("no checksum for %s in checksums.txt; nothing was installed", name)
}

func extract(archive []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the engram archive holds no engram binary")
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && filepath.Base(h.Name) == "engram" {
			return io.ReadAll(io.LimitReader(tr, maxDownload))
		}
	}
}
