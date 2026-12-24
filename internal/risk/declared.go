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

	"github.com/pavp/bushi/internal/content"
)

var (
	replyLine   = regexp.MustCompile(`(?im)(?:\brisk|^[ \t>*_•#` + "`" + `-]*(?:\d+[.)][ \t]*)?[*` + "`" + `]*(?:` + localLabels() + `))\**[ \t]*[:：]\**[ \t]*([^\n]*)`)
	trailerLine = regexp.MustCompile(`(?im)^[ \t]*risk:[ \t]*([^\n]*)`)
	code        = regexp.MustCompile(`\bR([1-6])\b`)
	number      = regexp.MustCompile(`\b\d+\b`)
	noneWord    = regexp.MustCompile(`(?i)^\W*none\b`)
)

// localLabels is the alternation of the translated labels; English "Risk" matches anywhere on a line, a translated
// one only at a line's start, since words such as "riesgo:" are ordinary prose.
func localLabels() string {
	var out []string
	for _, l := range content.RiskLabels {
		if !strings.EqualFold(l, "risk") {
			out = append(out, regexp.QuoteMeta(l))
		}
	}
	return strings.Join(out, "|")
}

// Declared reads the last risk line of a reply, in any of content.RiskLabels: "Risk: none" or
// "Riesgo: seguridad [R2], entrega [R5] (reason)". Its items are the R1 to R6 codes outside parentheses.
func Declared(msg string) ([]int, bool) {
	all := replyLine.FindAllStringSubmatch(msg, -1)
	if all == nil {
		return nil, false
	}
	var items []int
	for _, m := range code.FindAllStringSubmatch(outsideParens(all[len(all)-1][1]), -1) {
		v, _ := strconv.Atoi(m[1])
		if !slices.Contains(items, v) {
			items = append(items, v)
		}
	}
	return items, true
}

// Trailer reads the last Risk declaration of a commit message that starts a line, so "risk:" in prose
// or in the subject is not one: "Risk: none" or "Risk: item N (reason)", with several items allowed.
// Any other value is not a declaration. Numbers inside parenthesised reasons are not items.
func Trailer(msg string) ([]int, bool) {
	all := trailerLine.FindAllStringSubmatch(msg, -1)
	if all == nil {
		return nil, false
	}
	text := outsideParens(all[len(all)-1][1])
	if noneWord.MatchString(text) {
		return nil, true
	}
	i := strings.Index(strings.ToLower(text), "item")
	if i < 0 {
		return nil, false
	}
	var items []int
	for _, n := range number.FindAllString(text[i:], -1) {
		v, _ := strconv.Atoi(n)
		if !slices.Contains(items, v) {
			items = append(items, v)
		}
	}
	return items, len(items) > 0
}

// outsideParens drops every parenthesised part of s, nested ones included.
func outsideParens(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return b.String()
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
