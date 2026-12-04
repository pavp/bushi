package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestADownloadedEngramOffPathIsReusedNotDownloadedAgain(t *testing.T) {
	t.Parallel()
	fake := &fakeEngram{}
	opts := withRecord(t, setup(t))
	opts.Engram = fake.deps()
	opts.Engram.GOOS = "plan9"
	bin := filepath.Join(opts.RecordDir, "bin", "engram")
	os.MkdirAll(filepath.Dir(bin), 0o755)
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	want := bin + " setup claude-code --protocol=slim --allow-memory-writes"
	if !contains(fake.calls, want) {
		t.Errorf("calls = %v, want %q", fake.calls, want)
	}
	for _, c := range fake.calls {
		if strings.Contains(c, "brew") {
			t.Errorf("ran %q", c)
		}
	}
}
