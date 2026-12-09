package risk

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ErrMarker is a risk marker the hook cannot read: it holds a shell expansion, names no item or none, or
// names an item outside 1 to 6.
var ErrMarker = errors.New("unreadable risk marker")

var (
	markerLabel = regexp.MustCompile(`(?i)^[ \t]*risk[ \t]*:`)
	markerCode  = regexp.MustCompile(`\bR(\d+)\b`)
)

// Marker reads the text an agent echoes to declare a commit's risk, the English label only: "Risk: none" or
// "Risk: item N (reason)", several items allowed, or the reply line's R1 to R6 codes. Text without that label
// is not a marker. Numbers inside parenthesised reasons are not items. A marker holding $ or a backtick is
// refused, since what the shell prints is not what the hook reads.
func Marker(text string) ([]int, bool, error) {
	loc := markerLabel.FindStringIndex(text)
	if loc == nil {
		return nil, false, nil
	}
	if strings.ContainsAny(text, "$`") {
		return nil, true, fmt.Errorf("%w: %q holds a shell expansion", ErrMarker, text)
	}
	value := outsideParens(text[loc[1]:])
	if noneWord.MatchString(value) {
		return nil, true, nil
	}
	var nums []string
	for _, m := range markerCode.FindAllStringSubmatch(value, -1) {
		nums = append(nums, m[1])
	}
	rest := markerCode.ReplaceAllString(value, "")
	if i := strings.Index(strings.ToLower(rest), "item"); i >= 0 {
		nums = append(nums, number.FindAllString(rest[i:], -1)...)
	}
	var items []int
	for _, n := range nums {
		v, _ := strconv.Atoi(n)
		if v < 1 || v > 6 {
			return nil, true, fmt.Errorf("%w: %q names item %s, outside 1 to 6", ErrMarker, text, n)
		}
		if !slices.Contains(items, v) {
			items = append(items, v)
		}
	}
	if len(items) == 0 {
		return nil, true, fmt.Errorf("%w: %q names neither none nor an item", ErrMarker, text)
	}
	slices.Sort(items)
	return items, true, nil
}
