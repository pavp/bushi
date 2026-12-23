package selfupdate

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pavp/bushi/internal/atomicfile"
)

// Replace swaps the binary at path (symlinks followed) for bin. The new bytes are staged beside the
// target as <target>.new and renamed over it, so the target gets a new inode: macOS kills an arm64
// binary modified in place. check runs on the staged file; on any failure the old binary stays.
func Replace(path string, bin []byte, check func(staged string) error) (err error) {
	target, err := atomicfile.Target(path)
	if err != nil {
		return err
	}
	staged := target + ".new"
	if err := os.Remove(staged); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(staged)
		}
	}()
	if err := writeStaged(staged, bin); err != nil {
		return err
	}
	written, err := os.ReadFile(staged)
	if err != nil {
		return err
	}
	if !bytes.Equal(written, bin) {
		return fmt.Errorf("%s: read back differs from the download", staged)
	}
	if err := check(staged); err != nil {
		return fmt.Errorf("the new binary does not run (%v); the current one is kept", err)
	}
	if err := os.Rename(staged, target); err != nil {
		return err
	}
	return syncDir(filepath.Dir(target))
}

func writeStaged(path string, bin []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	if _, err := f.Write(bin); err != nil {
		f.Close()
		return err
	}
	if err := atomicfile.Sync(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return atomicfile.Sync(d)
}
