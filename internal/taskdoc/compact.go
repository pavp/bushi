package taskdoc

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
)

const keepEntries = 10

// Compact moves Log entries L2 through the tenth-last, with their continuation lines, to
// .bushi/tasks/archive/<name>.md, keeping L1 and the last ten, and never an open checkpoint or what
// follows it: SessionStart reads checkpoints from the document only. The entries task check reads as
// proof (see provingEntries) also stay, with their numbers, below the archive line, so compacting
// never changes its warnings. The archive is written before the document, so an interrupted run never
// loses an entry; a rerun skips the entries the archive already holds, by number, instead of
// appending them twice.
func Compact(repo, path string) (int, string, error) {
	name := strings.TrimSuffix(filepath.Base(path), ".md")
	archive := filepath.Join(filepath.Dir(path), "archive", name+".md")
	src, err := os.ReadFile(path)
	if err != nil {
		return 0, archive, err
	}
	if r := Check(name, src); len(r.Errors) > 0 {
		return 0, archive, fmt.Errorf("%s has errors; run bushi task check %s and fix them first", path, path)
	}
	if strings.Contains(string(src), "\r\n") {
		return 0, archive, fmt.Errorf("%s has CRLF line endings; convert it to LF first", path)
	}
	lines := strings.SplitAfter(string(src), "\n")
	type span struct{ start, end int }
	var entries []span
	var ids []string
	inLog, fenced := false, false
	for i, l := range lines {
		text := strings.TrimRight(l, "\n")
		if strings.HasPrefix(strings.TrimSpace(text), "```") {
			fenced = !fenced
			if inLog && len(entries) > 0 {
				entries[len(entries)-1].end = i + 1
			}
			continue
		}
		switch {
		case fenced:
			if inLog && len(entries) > 0 {
				entries[len(entries)-1].end = i + 1
			}
		case strings.HasPrefix(text, "## "):
			inLog = text == "## Log"
		case inLog && logLine.MatchString(text):
			ids = append(ids, logLine.FindStringSubmatch(text)[1])
			entries = append(entries, span{i, i + 1})
		case inLog && len(entries) > 0 && entries[len(entries)-1].end == i && (strings.HasPrefix(text, " ") || strings.HasPrefix(text, "\t")):
			entries[len(entries)-1].end = i + 1
		}
	}
	keepFrom := len(entries) - keepEntries
	if open := openCheckpoints(src); len(open) > 0 {
		if i := slices.Index(ids, open[0].id); i >= 0 {
			keepFrom = min(keepFrom, i)
		}
	}
	if keepFrom <= 1 {
		return 0, archive, nil
	}
	proving := provingEntries(docBody(src))
	var moved, kept []span
	for i, e := range entries[1:keepFrom] {
		if proving[ids[i+1]] {
			kept = append(kept, e)
		} else {
			moved = append(moved, e)
		}
	}
	if len(moved) == 0 {
		return 0, archive, nil
	}
	from, to := entries[1].start, entries[keepFrom-1].end
	l1 := entries[0]
	marker := -1
	for i := l1.start + 1; i < l1.end; i++ {
		if archiveMarker.MatchString(strings.TrimRight(lines[i], "\n")) {
			marker = i
		}
	}
	var archivedTo int
	fmt.Sscanf(ids[keepFrom-1], "L%d", &archivedTo)
	markLine := fmt.Sprintf("  L2-L%d are archived in .bushi/tasks/archive/%s.md\n", archivedTo, name)
	if len(kept) > 0 {
		markLine = strings.TrimSuffix(markLine, "\n") + keptBelow + "\n"
	}
	head := append([]string{}, lines[:from]...)
	if marker >= 0 {
		head[marker] = markLine
	} else {
		head = append(head[:l1.end], append([]string{markLine}, head[l1.end:]...)...)
	}
	for _, e := range kept {
		head = append(head, lines[e.start:e.end]...)
	}
	doc := []byte(strings.Join(head, "") + strings.Join(lines[to:], ""))
	if r := Check(name, doc); len(r.Errors) > 0 {
		return 0, archive, fmt.Errorf("compacting %s would leave it invalid (%s); nothing was changed", path, r.Errors[0])
	}
	var out []byte
	if old, err := os.ReadFile(archive); err == nil {
		out = old
	} else {
		out = []byte("# Archived Log of " + name + "\n\n")
	}
	archived := archivedEntries(out)
	for _, e := range moved {
		var n int
		fmt.Sscanf(strings.TrimPrefix(lines[e.start], "- "), "L%d", &n)
		if !archived[n] {
			out = append(out, strings.Join(lines[e.start:e.end], "")...)
		}
	}
	if err := os.MkdirAll(filepath.Dir(archive), 0o755); err != nil {
		return 0, archive, err
	}
	if _, err := atomicfile.Write(archive, out, 0o644); err != nil {
		return 0, archive, err
	}
	if _, err := atomicfile.Write(path, doc, 0o644); err != nil {
		return 0, archive, err
	}
	_ = Backup(repo, path, doc)
	return len(moved), archive, nil
}

// archivedEntries returns the Log entry numbers an archive holds, ignoring fenced lines; a kept entry
// archived later lands after higher numbers, so the archive is not in order.
func archivedEntries(archive []byte) map[int]bool {
	archived, fenced := map[int]bool{}, false
	for _, l := range strings.Split(string(archive), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fenced = !fenced
			continue
		}
		if m := logLine.FindStringSubmatch(l); m != nil && !fenced {
			var n int
			fmt.Sscanf(m[1], "L%d", &n)
			archived[n] = true
		}
	}
	return archived
}
