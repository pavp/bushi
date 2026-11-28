// Package hooklog records hook failures, which fail open and would otherwise leave no trace.
package hooklog

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxSize = 64 << 10

func Path(configDir string) string { return filepath.Join(configDir, "bushi", "hook.log") }

// Append writes one line; past maxSize the log first moves to hook.log.1, so at most two files exist.
// Each line is a single append write, so concurrent hooks do not interleave within a line.
func Append(configDir string, now time.Time, event, msg string) error {
	path := Path(configDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if fi, err := os.Stat(path); err == nil && fi.Size() >= maxSize {
		if err := os.Rename(path, path+".1"); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	msg = strings.Join(strings.Fields(msg), " ")
	_, err = fmt.Fprintf(f, "%s %s %s\n", now.UTC().Format(time.RFC3339), event, msg)
	return errors.Join(err, f.Close())
}

// Since returns the lines logged at or after t, oldest first; missing files mean no errors.
func Since(configDir string, t time.Time) ([]string, error) {
	var out []string
	for _, path := range []string{Path(configDir) + ".1", Path(configDir)} {
		f, err := os.Open(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64<<10), maxSize)
		for sc.Scan() {
			stamp, _, _ := strings.Cut(sc.Text(), " ")
			at, err := time.Parse(time.RFC3339, stamp)
			if err == nil && !at.Before(t) {
				out = append(out, sc.Text())
			}
		}
		err = errors.Join(sc.Err(), f.Close())
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
