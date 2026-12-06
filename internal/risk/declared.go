package risk

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	riskLine    = regexp.MustCompile(`(?i)\brisk:\W*([^\n]*)`)
	trailerLine = regexp.MustCompile(`(?im)^[ \t]*risk:[ \t]*([^\n]*)`)
	reason      = regexp.MustCompile(`\([^)]*\)`)
	number      = regexp.MustCompile(`\b\d+\b`)
)

// Declared reads the last Risk declaration of msg, on its own line or inline: "Risk: none" or
// "Risk: item N (reason)", with several items allowed. Numbers inside parenthesised reasons are not items.
func Declared(msg string) ([]int, bool) {
	return lastDeclaration(riskLine.FindAllStringSubmatch(msg, -1))
}

// Trailer reads the last Risk declaration of a commit message that starts a line, so "risk:" in prose
// or in the subject is not one.
func Trailer(msg string) ([]int, bool) {
	return lastDeclaration(trailerLine.FindAllStringSubmatch(msg, -1))
}

func lastDeclaration(all [][]string) ([]int, bool) {
	if all == nil {
		return nil, false
	}
	text := reason.ReplaceAllString(all[len(all)-1][1], "")
	var items []int
	if i := strings.Index(strings.ToLower(text), "item"); i >= 0 {
		for _, n := range number.FindAllString(text[i:], -1) {
			v, _ := strconv.Atoi(n)
			if !slices.Contains(items, v) {
				items = append(items, v)
			}
		}
	}
	return items, true
}

// Missing returns the raised items the declared ones omit, in ascending order.
func Missing(raised []Finding, declared []int) []int {
	var out []int
	for _, f := range raised {
		if !slices.Contains(declared, f.Item) && !slices.Contains(out, f.Item) {
			out = append(out, f.Item)
		}
	}
	slices.Sort(out)
	return out
}

// Fingerprint identifies the work in progress so a Stop that follows no change can stay silent: HEAD,
// the changed paths and modes against base, and the size and modification time of every changed and
// untracked path. It reads no file contents, so its cost follows the number of paths, not their size.
// --raw rather than --numstat: numstat diffs every changed file and costs as much as the full diff.
func Fingerprint(repo, base string) (string, error) {
	h := sha256.New()
	for _, args := range [][]string{
		{"rev-parse", "--verify", "--quiet", "HEAD"},
		{"diff", "--raw", "--no-renames", "-z", base},
		{"ls-files", "--others", "--exclude-standard", "-z"},
	} {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
		if err != nil && args[0] == "rev-parse" {
			// An unborn HEAD is a state of the work, not a failure.
			h.Write([]byte("unborn\x00"))
			continue
		}
		if err != nil {
			return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
		}
		h.Write(out)
		for _, path := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
			// --raw -z without renames alternates ":<modes> <ids> <status>" and the path.
			if args[0] == "rev-parse" || path == "" || strings.HasPrefix(path, ":") {
				continue
			}
			if fi, err := os.Lstat(filepath.Join(repo, path)); err == nil {
				fmt.Fprintf(h, "%s\x00%d\x00%d\x00", path, fi.Size(), fi.ModTime().UnixNano())
			} else {
				fmt.Fprintf(h, "%s\x00missing\x00", path)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
