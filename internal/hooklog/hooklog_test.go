package hooklog

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestAppendAndSince(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	if err := Append(dir, now.Add(-48*time.Hour), "post-tool-use", "old"); err != nil {
		t.Fatal(err)
	}
	if err := Append(dir, now, "session-start", "decode stdin:\nunexpected EOF"); err != nil {
		t.Fatal(err)
	}
	lines, err := Since(dir, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || lines[0] != "2026-11-28T10:00:00Z session-start decode stdin: unexpected EOF" {
		t.Errorf("Since = %q", lines)
	}
}

func TestSinceWithoutALogIsEmpty(t *testing.T) {
	lines, err := Since(t.TempDir(), time.Time{})
	if err != nil || len(lines) != 0 {
		t.Errorf("Since = %q, %v", lines, err)
	}
}

func TestRotationKeepsOnePreviousFile(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	big := strings.Repeat("x", 1024)
	for i := 0; i < 3*maxSize/1024; i++ {
		if err := Append(dir, now, "post-tool-use", big); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{Path(dir), Path(dir) + ".1"} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Size() > maxSize+2048 {
			t.Errorf("%s has %d bytes, over the cap", p, fi.Size())
		}
	}
	if _, err := os.Stat(Path(dir) + ".2"); !os.IsNotExist(err) {
		t.Errorf("a second rotated file exists: %v", err)
	}
	lines, err := Since(dir, time.Time{})
	if err != nil || len(lines) < maxSize/1024 {
		t.Errorf("Since read %d lines across both files, err %v", len(lines), err)
	}
}
