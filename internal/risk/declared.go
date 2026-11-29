package risk

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os/exec"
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

// Fingerprint identifies the work in progress: HEAD, the diff against base and the untracked files'
// contents, so a Stop that follows no change can stay silent.
func Fingerprint(repo, base string) (string, error) {
	h := sha256.New()
	for _, args := range [][]string{
		{"rev-parse", "HEAD"},
		{"diff", "--binary", base},
		{"ls-files", "--others", "--exclude-standard", "-z"},
	} {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
		if err != nil {
			return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
		}
		h.Write(out)
		if args[0] == "ls-files" && len(out) > 0 {
			cmd := exec.Command("git", "-C", repo, "hash-object", "--stdin-paths")
			cmd.Stdin = strings.NewReader(strings.ReplaceAll(strings.TrimSuffix(string(out), "\x00"), "\x00", "\n"))
			hashes, err := cmd.Output()
			if err != nil {
				return "", fmt.Errorf("git hash-object: %w", err)
			}
			h.Write(hashes)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
