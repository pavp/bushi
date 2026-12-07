package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/taskdoc"
)

const archiveUsage = "bushi task archive [<name>] [--yes] [--dropped]"

var logEntryLine = regexp.MustCompile("^- L([1-9][0-9]*) [0-9]{4}-[0-9]{2}-[0-9]{2} ")

// runTaskArchive lists, or with --yes moves, the task documents that can be archived. A document moves
// before its plan-gate key and backup copy are handled, so a failure after the move leaves it moved and
// says what was not cleaned.
func runTaskArchive(args []string, stdout, stderr io.Writer) int {
	var name string
	yes, dropped := false, false
	for _, a := range args {
		switch {
		case a == "--yes":
			yes = true
		case a == "--dropped":
			dropped = true
		case name == "" && !strings.HasPrefix(a, "-") && a == filepath.Base(a) && !strings.HasSuffix(a, ".md"):
			name = a
		default:
			fmt.Fprintf(stderr, "usage: %s\n", archiveUsage)
			return 2
		}
	}
	if dropped && name == "" {
		fmt.Fprintf(stderr, "bushi task archive: --dropped needs a name\nusage: %s\n", archiveUsage)
		return 2
	}
	root := repoRoot()
	dir := filepath.Join(root, taskdoc.Dir)
	paths, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	if name != "" {
		paths = []string{filepath.Join(dir, name+".md")}
		if _, err := os.Stat(paths[0]); err != nil {
			fmt.Fprintf(stderr, "bushi task archive: %v\n", err)
			return 2
		}
	}
	code, archivable, named := 0, 0, name != ""
	for _, path := range paths {
		name := strings.TrimSuffix(filepath.Base(path), ".md")
		rel := filepath.ToSlash(filepath.Join(taskdoc.Dir, "archive", name))
		d, err := taskdoc.CanArchive(root, path, dropped)
		switch {
		case err != nil:
			fmt.Fprintf(stderr, "bushi task archive: %s: %v\n", name, err)
			code = 1
			continue
		case !d.Archivable:
			out := stdout
			if named {
				out, code = stderr, 1
			}
			fmt.Fprintf(out, "keeps %s: %s; next: %s\n", name, d.Reason, d.Next)
			continue
		case fileExists(filepath.Join(dir, "archive", name, "task.md")):
			fmt.Fprintf(stderr, "bushi task archive: %s/task.md already exists; pick that archive up by hand, then try again\n", rel)
			code = 1
			continue
		}
		archivable++
		if !yes {
			fmt.Fprintf(stdout, "would archive %s: %s; %s", name, d.Reason, wouldMove(root, path, rel))
			continue
		}
		moved, problems := archiveDocument(root, path, rel, dropped)
		if moved != "" {
			fmt.Fprintf(stdout, "archived %s: %s (%s)\n", name, moved, d.Reason)
		}
		if len(problems) > 0 {
			fmt.Fprintf(stderr, "bushi task archive: %s: %s\n", name, strings.Join(problems, "; "))
			code = 1
		}
	}
	switch {
	case archivable == 0 && !named:
		fmt.Fprintln(stdout, "Nothing to archive.")
	case archivable > 0 && !yes:
		fmt.Fprintln(stdout, "Nothing changed; run with --yes to archive.")
	}
	return code
}

func wouldMove(root, path, rel string) string {
	out := fmt.Sprintf("moves %s to %s/task.md", filepath.ToSlash(filepath.Join(taskdoc.Dir, filepath.Base(path))), rel)
	if _, ok := taskdoc.FlatArchive(path); ok {
		out += fmt.Sprintf(" and its flat Log archive to %s/log.md", rel)
	}
	keys, err := claude.DropGateKeys(root, path, true)
	if err != nil {
		return out + fmt.Sprintf("; the plan-gate state is unreadable and stays as it is: %v\n", err)
	}
	return out + fmt.Sprintf("; drops %d plan-gate key%s\n", len(keys), plural(len(keys)))
}

// archiveDocument returns where the document went, empty when it did not move, and what failed.
func archiveDocument(root, path, rel string, dropped bool) (moved string, problems []string) {
	logPath, err := taskdoc.MoveFlatArchive(path)
	if err != nil {
		return "", []string{err.Error()}
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return "", []string{err.Error()}
	}
	doc := taskdoc.RepointArchiveMarker(src, strings.TrimSuffix(filepath.Base(path), ".md"))
	if dropped {
		doc = appendDroppedLine(doc)
	}
	if !bytes.Equal(doc, src) {
		if _, err := atomicfile.Write(path, doc, 0o644); err != nil {
			return "", []string{err.Error()}
		}
	}
	dest := filepath.Join(filepath.Dir(path), "archive", strings.TrimSuffix(filepath.Base(path), ".md"), "task.md")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", []string{err.Error()}
	}
	if err := os.Rename(path, dest); err != nil {
		return "", []string{err.Error()}
	}
	moved = rel + "/task.md"
	if logPath != "" {
		moved += ", Log in " + rel + "/log.md"
	}
	if _, err := claude.DropGateKeys(root, path, false); err != nil {
		problems = append(problems, fmt.Sprintf("moved to %s, but its plan-gate key was not dropped: %v", moved, err))
	}
	if !bytes.Equal(doc, src) {
		_ = taskdoc.Backup(root, path, doc)
	}
	if _, err := taskdoc.ArchiveBackup(root, path); err != nil {
		problems = append(problems, fmt.Sprintf("moved to %s, but its backup copy was not moved: %v", moved, err))
	}
	return moved, problems
}

// appendDroppedLine ends the Log with the decision that archived the document, or returns the document
// as it is when the Log has no entry to number from.
func appendDroppedLine(src []byte) []byte {
	lines := strings.SplitAfter(string(src), "\n")
	inLog, fenced, last, n := false, false, -1, 0
	for i, l := range lines {
		text := strings.TrimRight(l, "\r\n")
		if strings.HasPrefix(strings.TrimSpace(text), "```") {
			fenced = !fenced
		} else if !fenced && strings.HasPrefix(text, "## ") {
			inLog = text == "## Log"
			continue
		}
		if !inLog || strings.TrimSpace(text) == "" {
			continue
		}
		last = i
		if m := logEntryLine.FindStringSubmatch(text); m != nil && !fenced {
			var id int
			fmt.Sscanf(m[1], "%d", &id)
			n = max(n, id)
		}
	}
	if n == 0 {
		return src
	}
	if !strings.HasSuffix(lines[last], "\n") {
		lines[last] += "\n"
	}
	entry := fmt.Sprintf("- L%d %s decision: archived unmerged with bushi task archive --dropped\n", n+1, time.Now().Format(time.DateOnly))
	return []byte(strings.Join(lines[:last+1], "") + entry + strings.Join(lines[last+1:], ""))
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
