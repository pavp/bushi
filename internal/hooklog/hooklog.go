// Package hooklog records hook failures, which fail open and would otherwise leave no trace, and the
// denial ledger, the rules hooks refused calls by.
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
func Append(configDir string, now time.Time, event, msg string) error {
	return AppendTo(Path(configDir), now, event, msg)
}

// AppendTo writes one line to the log at path in the hook log's format and rotation.
func AppendTo(path string, now time.Time, event, msg string) error {
	msg = strings.Join(strings.Fields(msg), " ")
	return appendRotating(path, fmt.Appendf(nil, "%s %s %s\n", now.UTC().Format(time.RFC3339), event, msg))
}

// appendRotating moves path to path.1 once it reaches maxSize, then appends data in a single write, so
// concurrent hooks do not interleave within it.
func appendRotating(path string, data []byte) error {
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
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

// Since returns the lines logged at or after t, oldest first; missing files mean no errors.
func Since(configDir string, t time.Time) ([]string, error) {
	var out []string
	err := scan(Path(configDir), func(line string) {
		stamp, _, _ := strings.Cut(line, " ")
		at, err := time.Parse(time.RFC3339, stamp)
		if err == nil && !at.Before(t) {
			out = append(out, line)
		}
	})
	return out, err
}

// scan calls fn for each line of path.1, then of path; missing files are skipped.
func scan(path string, fn func(string)) error {
	for _, p := range []string{path + ".1", path} {
		f, err := os.Open(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64<<10), maxSize)
		for sc.Scan() {
			fn(sc.Text())
		}
		if err := errors.Join(sc.Err(), f.Close()); err != nil {
			return err
		}
	}
	return nil
}
