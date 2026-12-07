package taskdoc

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
)

const keepEntries = 10

// Compact moves Log entries L2 through the tenth-last, with their continuation lines, to
// .bushi/tasks/archive/<name>/log.md, keeping L1 and the last ten, and never an open checkpoint or what
// follows it: SessionStart reads checkpoints from the document only. The entries task check reads as
// proof (see provingEntries) also stay, with their numbers, below the archive line, so compacting
// never changes its warnings. The archive is written before the document, so an interrupted run never
// loses an entry; a rerun skips the entries the archive already holds, by number, instead of
// appending them twice. A flat archive/<name>.md from an earlier version moves into the folder first,
// also when nothing is left to compact, and the document's archive line follows it.
func Compact(repo, path string) (int, string, error) {
	name := strings.TrimSuffix(filepath.Base(path), ".md")
	flat, _ := FlatArchive(path)
	archive := archivePath(path)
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
	entries, ids, marker := scanLog(lines)
	if err := moveFlatArchive(flat, archive); err != nil {
		return 0, archive, err
	}
	// Without compacting, only a marker line naming the flat file changes.
	fixMarker := func() (int, string, error) {
		doc := repointMarker(lines, marker, name)
		if bytes.Equal(doc, src) {
			return 0, archive, nil
		}
		if _, err := atomicfile.Write(path, doc, 0o644); err != nil {
			return 0, archive, err
		}
		_ = Backup(repo, path, doc)
		return 0, archive, nil
	}
	keepFrom := len(entries) - keepEntries
	if open := openCheckpoints(src); len(open) > 0 {
		if i := slices.Index(ids, open[0].id); i >= 0 {
			keepFrom = min(keepFrom, i)
		}
	}
	if keepFrom <= 1 {
		return fixMarker()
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
		return fixMarker()
	}
	from, to := entries[1].start, entries[keepFrom-1].end
	l1 := entries[0]
	var archivedTo int
	fmt.Sscanf(ids[keepFrom-1], "L%d", &archivedTo)
	markLine := fmt.Sprintf("  L2-L%d are archived in .bushi/tasks/archive/%s/log.md\n", archivedTo, name)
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

type span struct{ start, end int }

// scanLog returns the Log entries as line spans, their ids, and the index of the archive line under L1, or -1.
func scanLog(lines []string) (entries []span, ids []string, marker int) {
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
	marker = -1
	if len(entries) > 0 {
		for i := entries[0].start + 1; i < entries[0].end; i++ {
			if archiveMarker.MatchString(strings.TrimRight(lines[i], "\n")) {
				marker = i
			}
		}
	}
	return entries, ids, marker
}

func repointMarker(lines []string, marker int, name string) []byte {
	if marker >= 0 {
		lines = slices.Clone(lines)
		lines[marker] = strings.Replace(lines[marker], ".bushi/tasks/archive/"+name+".md", ".bushi/tasks/archive/"+name+"/log.md", 1)
	}
	return []byte(strings.Join(lines, ""))
}

// RepointArchiveMarker points the archive line of the document named name at its folder's log.md, valid or not.
func RepointArchiveMarker(src []byte, name string) []byte {
	lines := strings.SplitAfter(string(src), "\n")
	_, _, marker := scanLog(lines)
	return repointMarker(lines, marker, name)
}

// FlatArchive is the archive/<name>.md an earlier version wrote beside doc, and whether it exists.
func FlatArchive(doc string) (string, bool) {
	flat := filepath.Join(filepath.Dir(doc), "archive", strings.TrimSuffix(filepath.Base(doc), ".md")+".md")
	_, err := os.Stat(flat)
	return flat, err == nil
}

func archivePath(doc string) string {
	return filepath.Join(filepath.Dir(doc), "archive", strings.TrimSuffix(filepath.Base(doc), ".md"), "log.md")
}

// MoveFlatArchive moves doc's flat archive into its folder and returns where it went, empty when there was none.
func MoveFlatArchive(doc string) (string, error) {
	flat, ok := FlatArchive(doc)
	if !ok {
		return "", nil
	}
	archive := archivePath(doc)
	return archive, moveFlatArchive(flat, archive)
}

// moveFlatArchive moves a flat archive/<name>.md to archive/<name>/log.md, keeping its content; two
// archives for one document are never merged silently.
func moveFlatArchive(flat, archive string) error {
	if _, err := os.Stat(flat); err != nil {
		return nil
	}
	if _, err := os.Stat(archive); err == nil {
		return fmt.Errorf("both %s and %s exist; append the entries of the first to the second by hand, then delete the first and run bushi task compact again", flat, archive)
	}
	if err := os.MkdirAll(filepath.Dir(archive), 0o755); err != nil {
		return err
	}
	return os.Rename(flat, archive)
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
