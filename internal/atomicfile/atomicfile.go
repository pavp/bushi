package atomicfile

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// skipSync leaves files in the system's cache in test binaries only: a full flush takes macOS milliseconds, and
// no test outlives a power cut.
var skipSync = testing.Testing()

// Write replaces path with data and reports whether the bytes on disk changed.
// A symlink is written through to its target; an existing file keeps its mode,
// otherwise mode applies.
func Write(path string, data []byte, mode os.FileMode) (bool, error) {
	target, err := Target(path)
	if err != nil {
		return false, err
	}
	if info, err := os.Stat(target); err == nil {
		current, err := os.ReadFile(target)
		if err != nil {
			return false, err
		}
		if bytes.Equal(current, data) {
			return false, nil
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}

	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".bushi-*")
	if err != nil {
		return false, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := writeAndSync(tmp, data, mode); err != nil {
		return false, err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return false, err
	}
	return true, syncDir(dir)
}

// Target is the file a write to path lands in: symlinks, dangling ones included, are followed.
func Target(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err == nil {
		return real, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	// A dangling symlink points at the file the user wants; renaming over the link would replace it.
	for hops := 0; hops < 40; hops++ {
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return path, nil
		}
		link, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(link) {
			link = filepath.Join(filepath.Dir(path), link)
		}
		path = link
	}
	return "", errors.New(path + ": too many levels of symbolic links")
}

func writeAndSync(f *os.File, data []byte, mode os.FileMode) error {
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if err := Sync(f); err != nil {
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
	return Sync(d)
}

// Sync flushes f to the disk, so what it holds survives a power cut.
func Sync(f *os.File) error {
	if skipSync {
		return nil
	}
	return f.Sync()
}
