package threads

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// Env returns the per-thread variables the launch command sets, so a thread's servers, databases and
// containers stay apart from the other threads' without any file in its worktree.
func Env(root, worktree string, thread, port int) map[string]string {
	k := strconv.Itoa(thread)
	return map[string]string{
		"BUSHI_THREAD":         k,
		"BUSHI_ROOT_PATH":      root,
		"BUSHI_WORKTREE_PATH":  worktree,
		"BUSHI_PORT":           strconv.Itoa(port),
		"BUSHI_DB_SUFFIX":      "_t" + k,
		"COMPOSE_PROJECT_NAME": composeName(filepath.Base(root)) + "-" + k,
	}
}

var composeInvalid = regexp.MustCompile(`[^a-z0-9_-]+`)

// composeName follows Compose's project name rule: lowercase letters, digits, dashes and underscores.
func composeName(s string) string {
	return strings.Trim(composeInvalid.ReplaceAllString(strings.ToLower(s), "-"), "-_")
}

// FreePortBlock returns the first port from from on, in steps of 10, whose block of 10 ports can all be
// listened on locally.
func FreePortBlock(from int) (int, error) {
	for base := from; base+9 <= 65535; base += 10 {
		if blockFree(base) {
			return base, nil
		}
	}
	return 0, fmt.Errorf("threads: no free block of 10 ports from %d", from)
}

// blockFree tries every local address, since a server on the wildcard or on IPv6 leaves 127.0.0.1 free; an
// address this host lacks says nothing about the port.
func blockFree(base int) bool {
	for p := base; p < base+10; p++ {
		for _, host := range []string{"127.0.0.1", "0.0.0.0", "::1", "::"} {
			l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(p)))
			if errors.Is(err, syscall.EADDRINUSE) {
				return false
			}
			if err == nil {
				l.Close()
			}
		}
	}
	return true
}

// CopyEnvironment copies into a thread's worktree what a checkout has but git does not carry:
// CLAUDE.local.md and the files .worktreeinclude matches. Only files git ignores are copied, so the
// thread's tree stays clean, and a file the worktree already has is never overwritten. It returns the
// paths copied, relative to root.
func CopyEnvironment(root, worktree string) ([]string, error) {
	var paths []string
	if _, err := os.Stat(filepath.Join(root, "CLAUDE.local.md")); err == nil {
		paths = append(paths, "CLAUDE.local.md")
	}
	if _, err := os.Stat(filepath.Join(root, ".worktreeinclude")); err == nil {
		out, err := exec.Command("git", "-C", root, "ls-files", "--others", "--ignored", "-z", "--exclude-from=.worktreeinclude").Output()
		if err != nil {
			return nil, fmt.Errorf("threads: .worktreeinclude: %w", err)
		}
		paths = append(paths, strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")...)
	}
	var copied []string
	for _, p := range paths {
		if p == "" || exec.Command("git", "-C", root, "check-ignore", "-q", "--", p).Run() != nil {
			continue
		}
		ok, err := copyNew(filepath.Join(root, p), worktree, p)
		if err != nil {
			return copied, err
		}
		if ok {
			copied = append(copied, p)
		}
	}
	return copied, nil
}

// copyNew copies a regular file to rel under worktree with its exact mode, unless the destination exists or a
// directory on the way is a symlink: the thread's branch may commit one pointing outside its worktree.
func copyNew(src, worktree, rel string) (bool, error) {
	fi, err := os.Lstat(src)
	if err != nil || !fi.Mode().IsRegular() {
		return false, err
	}
	if !realDirs(worktree, filepath.Dir(rel)) {
		return false, nil
	}
	dst := filepath.Join(worktree, rel)
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	in, err := os.Open(src)
	if err == nil {
		_, err = io.Copy(out, in)
		in.Close()
	}
	if err == nil {
		err = out.Chmod(fi.Mode().Perm())
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		return false, err
	}
	return true, nil
}

// realDirs creates the directories of dir under worktree one by one and reports false when one of them is
// already something other than a real directory.
func realDirs(worktree, dir string) bool {
	path := worktree
	for _, part := range strings.Split(filepath.ToSlash(dir), "/") {
		if part == "." || part == "" {
			continue
		}
		path = filepath.Join(path, part)
		if err := os.Mkdir(path, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
			return false
		}
		if fi, err := os.Lstat(path); err != nil || !fi.IsDir() {
			return false
		}
	}
	return true
}

// WriteInside writes data to rel under worktree as a new file, refusing a path whose directories are not
// real directories inside it and a file that already exists.
func WriteInside(worktree, rel string, data []byte) error {
	if !realDirs(worktree, filepath.Dir(rel)) {
		return fmt.Errorf("threads: %s: a directory on the way is not a real directory in %s", rel, worktree)
	}
	f, err := os.OpenFile(filepath.Join(worktree, rel), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
