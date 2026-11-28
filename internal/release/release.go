package release

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
)

// MaxDownload caps every release asset read into memory.
const MaxDownload = 256 << 20

// Fetch reads a URL that must answer 200, refusing a body over MaxDownload.
func Fetch(ctx context.Context, client *http.Client, url string) ([]byte, error) {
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
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxDownload+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxDownload {
		return nil, fmt.Errorf("GET %s: larger than %d bytes", url, MaxDownload)
	}
	return data, nil
}

// VerifyChecksum requires a checksums.txt line for exactly this asset name with a matching sha256.
func VerifyChecksum(sums []byte, name string, archive []byte) error {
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

// Extract returns the regular file named binary from a .tar.gz archive.
func Extract(archive []byte, binary string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("the %s archive holds no %s binary", binary, binary)
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && filepath.Base(h.Name) == binary {
			return io.ReadAll(io.LimitReader(tr, MaxDownload))
		}
	}
}
