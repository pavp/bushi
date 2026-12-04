package taskdoc

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Surface is one slice's line in ## Slices: its forecast of changed lines and the paths it may change.
type Surface struct {
	Low, High int
	Paths     []string
}

// Numbers carry no leading zero, so a line reads one way as written and as parsed.
var surfaceLine = regexp.MustCompile(`^- ([1-9]\d*) (0|[1-9]\d*)-(0|[1-9]\d*): (\S.*)$`)

const surfaceForm = "write one line per slice as \"- <slice> <low>-<high>: <path or glob>, <path or glob>\", for example \"- 2 150-250: internal/x/**, cmd/y.go\""

func parseSurface(text string) (int, Surface, error) {
	m := surfaceLine.FindStringSubmatch(text)
	if m == nil {
		return 0, Surface{}, errors.New("is not a slice line")
	}
	n, _ := strconv.Atoi(m[1])
	lo, _ := strconv.Atoi(m[2])
	hi, _ := strconv.Atoi(m[3])
	if lo > hi {
		return n, Surface{}, fmt.Errorf("has its low forecast %d above its high %d", lo, hi)
	}
	s := Surface{Low: lo, High: hi}
	for _, p := range strings.Split(m[4], ", ") {
		if err := checkSurfacePath(p); err != nil {
			return n, Surface{}, err
		}
		s.Paths = append(s.Paths, p)
	}
	return n, s, nil
}

// checkSurfacePath accepts a repository-relative path or glob: * and ? within a segment, ** for any
// depth, never leaving the repository and never inside .bushi/, which is Bushi's own.
func checkSurfacePath(p string) error {
	bad := fmt.Errorf("path %q is not a repository-relative path or glob (no leading / or ~, no . or .. or empty segment, no trailing /, no backslash or comma, not under .bushi/)", p)
	if p == "" || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || strings.ContainsAny(p, "\\,") {
		return bad
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return bad
		}
	}
	if p == ".bushi" || strings.HasPrefix(p, ".bushi/") {
		return bad
	}
	if _, err := path.Match(strings.ReplaceAll(p, "**", "*"), ""); err != nil {
		return bad
	}
	return nil
}

// checkSliceSection validates ## Slices: one well-formed line per slice of the plan; a thread's
// document may keep lines of slices outside its own rows.
func checkSliceSection(r *Result, lines []bodyLine, rows []int, thread bool) {
	seen := map[int]bool{}
	for _, l := range lines {
		if l.fenced {
			continue
		}
		n, _, err := parseSurface(l.text)
		switch {
		case err != nil:
			r.errorf(l.n, "## Slices line %q %s; %s", l.text, err, surfaceForm)
		case !thread && !slices.Contains(rows, n):
			r.errorf(l.n, "## Slices names slice %d, which has no row in slices:; %s", n, surfaceForm)
		case seen[n]:
			r.errorf(l.n, "## Slices has more than one line for slice %d; keep one line per slice", n)
		}
		seen[n] = true
	}
}

func rowNumbers(src []byte) []int {
	var nums []int
	for _, r := range SliceRows(src) {
		nums = append(nums, r.Number)
	}
	return nums
}

// SliceSectionLines returns the non-blank lines of ## Slices as written; fenced ones, fence lines
// included, only when withFenced.
func SliceSectionLines(src []byte, withFenced bool) []string {
	var out []string
	for _, l := range docBody(src)["Slices"] {
		if withFenced || !l.fenced {
			out = append(out, l.text)
		}
	}
	return out
}

// SliceSurfaces returns each slice's ## Slices line by slice number; lines that do not validate are left out.
func SliceSurfaces(src []byte) map[int]Surface {
	out := map[int]Surface{}
	for _, l := range docBody(src)["Slices"] {
		if n, s, err := parseSurface(l.text); err == nil && !l.fenced {
			out[n] = s
		}
	}
	return out
}
