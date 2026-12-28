// Package worktree brings into a linked git worktree the ignored local files its main checkout has.
package worktree

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// includeFile is the list other tools read too, in gitignore syntax, of what a new worktree needs.
const includeFile = ".worktreeinclude"

// A hook that outlives its time copies nothing at all, so a list that names a dependency directory is refused.
const (
	maxFiles = 200
	maxBytes = 50 << 20
)

// CopyIgnored copies into the linked worktree that holds dir the files its main checkout's .worktreeinclude matches,
// or its .env* files when it has none, and returns their paths. Both checkouts must ignore a file, so that no copy can
// be committed by mistake, and a file already there stays as it is. Elsewhere it does nothing.
func CopyIgnored(dir string) ([]string, error) {
	top, err := git(dir, "", "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, nil
	}
	worktree := strings.TrimSuffix(top, "\n")
	root := mainCheckout(worktree)
	if root == "" {
		return nil, nil
	}
	paths, err := wanted(root)
	if err != nil {
		return nil, err
	}
	paths = slices.DeleteFunc(paths, func(p string) bool {
		_, err := os.Lstat(filepath.Join(worktree, p))
		return err == nil || !realDirs("", worktree, path.Dir(p))
	})
	for _, checkout := range []string{root, worktree} {
		if paths, err = ignored(checkout, paths); err != nil {
			return nil, err
		}
	}
	if err := withinLimits(root, paths); err != nil {
		return nil, err
	}
	var copied []string
	var failed error
	for _, p := range paths {
		ok, err := copyNew(root, worktree, p)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("copy %s: %w", p, err))
		}
		if ok {
			copied = append(copied, p)
		}
	}
	return copied, failed
}

// mainCheckout is the checkout worktree was made from, or "" when it is that one itself or there is none.
func mainCheckout(worktree string) string {
	list, err := git(worktree, "", "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(list, "\x00\x00")
	fields := strings.Split(first, "\x00")
	root := strings.TrimPrefix(fields[0], "worktree ")
	if slices.Contains(fields, "bare") {
		return ""
	}
	a, errA := os.Stat(root)
	b, errB := os.Stat(worktree)
	if errA != nil || errB != nil || os.SameFile(a, b) {
		return ""
	}
	// With --separate-git-dir git lists the git directory first, not a checkout.
	if inside, err := git(root, "", "rev-parse", "--is-inside-work-tree"); err != nil || inside != "true\n" {
		return ""
	}
	return root
}

func wanted(root string) ([]string, error) {
	if _, err := os.Stat(filepath.Join(root, includeFile)); err == nil {
		out, err := git(root, "", "ls-files", "--others", "--ignored", "-z", "--exclude-from="+includeFile)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", includeFile, err)
		}
		return split(out), nil
	}
	// --directory keeps git out of ignored directories, whose .env files are the dependencies' own.
	out, err := git(root, "", "ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z")
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(split(out), func(p string) bool {
		return strings.HasSuffix(p, "/") || !strings.HasPrefix(path.Base(p), ".env")
	}), nil
}

func ignored(checkout string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	out, err := git(checkout, strings.Join(paths, "\x00")+"\x00", "check-ignore", "-z", "--stdin")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, nil
	}
	return split(out), err
}

func withinLimits(root string, paths []string) error {
	var size int64
	for _, p := range paths {
		if fi, err := os.Lstat(filepath.Join(root, p)); err == nil {
			size += fi.Size()
		}
	}
	if len(paths) > maxFiles || size > maxBytes {
		return fmt.Errorf("%d files (%d MiB) to copy, over the limit of %d files and %d MiB: name fewer in %s", len(paths), size>>20, maxFiles, maxBytes>>20, includeFile)
	}
	return nil
}

// copyNew copies a regular file with its exact mode, unless the destination exists.
func copyNew(root, worktree, rel string) (bool, error) {
	src := filepath.Join(root, rel)
	fi, err := os.Lstat(src)
	if err != nil || !fi.Mode().IsRegular() {
		return false, err
	}
	if !realDirs(root, worktree, path.Dir(rel)) {
		return false, nil
	}
	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()
	dst := filepath.Join(worktree, rel)
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Chmod(fi.Mode().Perm())
	}
	if err = errors.Join(err, out.Close()); err != nil {
		os.Remove(dst)
		return false, err
	}
	return true, nil
}

// realDirs reports whether the directories of dir under worktree are real ones, since a branch may commit a symlink
// that leads outside. Given root, it makes the missing ones with the mode they have there.
func realDirs(root, worktree, dir string) bool {
	at := ""
	for _, part := range strings.Split(dir, "/") {
		at = filepath.Join(at, part)
		if root != "" {
			from, err := os.Stat(filepath.Join(root, at))
			if err != nil {
				return false
			}
			if err := os.Mkdir(filepath.Join(worktree, at), from.Mode().Perm()); err != nil && !errors.Is(err, os.ErrExist) {
				return false
			}
		}
		fi, err := os.Lstat(filepath.Join(worktree, at))
		if root == "" && errors.Is(err, os.ErrNotExist) {
			return true
		}
		if err != nil || !fi.IsDir() {
			return false
		}
	}
	return true
}

func git(dir, stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.Output()
	return string(out), err
}

func split(out string) []string {
	return slices.DeleteFunc(strings.Split(out, "\x00"), func(p string) bool { return p == "" })
}
