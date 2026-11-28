package selfpath

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func brewLayout(t *testing.T) (link, cellar string) {
	t.Helper()
	dir := t.TempDir()
	cellar = filepath.Join(dir, "Cellar", "bushi", "1.0.0", "bin", "bushi")
	link = filepath.Join(dir, "bin", "bushi")
	for _, d := range []string{filepath.Dir(cellar), filepath.Dir(link)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(cellar, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(cellar, link); err != nil {
		t.Fatal(err)
	}
	return link, cellar
}

func found(p string) func(string) (string, error) {
	return func(string) (string, error) { return p, nil }
}

func TestStableKeepsTheSymlinkFoundOnPath(t *testing.T) {
	link, cellar := brewLayout(t)
	if got := Stable("bushi", cellar, found(link)); got != link {
		t.Errorf("Stable = %q, want %q", got, link)
	}
}

func TestStableKeepsAnInvocationByPath(t *testing.T) {
	link, cellar := brewLayout(t)
	if got := Stable(link, cellar, found("")); got != link {
		t.Errorf("Stable = %q, want %q", got, link)
	}
}

func TestStableFallsBackWhenTheInvocationIsAnotherFile(t *testing.T) {
	_, cellar := brewLayout(t)
	other, _ := brewLayout(t)
	if got := Stable("bushi", cellar, found(other)); got != cellar {
		t.Errorf("Stable = %q, want the executable %q", got, cellar)
	}
}

func TestStableFallsBackWhenNotOnPath(t *testing.T) {
	_, cellar := brewLayout(t)
	notFound := func(string) (string, error) { return "", errors.New("not found") }
	if got := Stable("bushi", cellar, notFound); got != cellar {
		t.Errorf("Stable = %q, want the executable %q", got, cellar)
	}
}
