package taskdoc

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
)

// BackupPath is where the copy of doc lives: under the git common dir, which git worktree remove
// and git clean -fdx leave alone, unlike the excluded .bushi/.
func BackupPath(repo, doc string) (string, error) {
	common, err := git(repo, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(repo, common)
	}
	return filepath.Join(common, "bushi", "tasks", filepath.Base(doc)), nil
}

// Backup keeps a copy of a valid task document.
func Backup(repo, doc string, src []byte) error {
	p, err := BackupPath(repo, doc)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	_, err = atomicfile.Write(p, src, 0o644)
	return err
}

// ArchiveBackup moves doc's copy to tasks/archive/<name>/task.md beside the live copies, where
// MissingWithCopy does not look, so an archived document survives git clean -fdx without being offered for
// restore. It returns where the copy went, empty when there was none.
func ArchiveBackup(repo, doc string) (string, error) {
	src, err := BackupPath(repo, doc)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(src); os.IsNotExist(err) {
		return "", nil
	}
	dest := filepath.Join(filepath.Dir(src), "archive", strings.TrimSuffix(filepath.Base(doc), ".md"), "task.md")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	return dest, os.Rename(src, dest)
}

type Missing struct{ Doc, Copy string }

// MissingWithCopy lists the documents owning branch that are gone from .bushi/tasks but have a copy.
func MissingWithCopy(repo, branch string) []Missing {
	probe, err := BackupPath(repo, "x.md")
	if err != nil {
		return nil
	}
	copies, _ := filepath.Glob(filepath.Join(filepath.Dir(probe), "*.md"))
	var out []Missing
	for _, c := range copies {
		src, err := os.ReadFile(c)
		if err != nil || !Owns(FrontmatterValue(src, "branch"), branch) {
			continue
		}
		doc := filepath.Join(repo, Dir, filepath.Base(c))
		if _, err := os.Stat(doc); os.IsNotExist(err) {
			out = append(out, Missing{Doc: doc, Copy: c})
		}
	}
	return out
}

// BackupState reports the copy as "up to date", "older than the document", "missing" or "unknown".
func BackupState(repo, doc string, src []byte) string {
	p, err := BackupPath(repo, doc)
	if err != nil {
		return "unknown"
	}
	got, err := os.ReadFile(p)
	switch {
	case err != nil:
		return "missing"
	case strings.TrimSpace(string(got)) == strings.TrimSpace(string(src)):
		return "up to date"
	}
	return "older than the document"
}
