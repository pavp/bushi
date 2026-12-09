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
	markerRange = regexp.MustCompile(`(?i)\d[ \t]*(?:[./-]|to\b)|-[ \t]*\d`)
	markerExtra = regexp.MustCompile(`(?i)\d|\bitem|\bR\d`)
)

// Marker reads the text an agent echoes to declare a commit's risk, the English label only: "Risk: none" or
// "Risk: item N (reason)", several items allowed, or the reply line's R1 to R6 codes. Text without that label
// is not a marker. Several Risk lines declare the union of their items; a text that mixes them with other lines,
// a "none" that also names an item, a range or a fraction is refused rather than guessed. Numbers inside
// parenthesised reasons are not items. A marker holding $ or a backtick is refused, since what the shell prints
// is not what the hook reads.
func Marker(text string) ([]int, bool, error) {
	var lines []string
	labelled := false
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		lines = append(lines, l)
		labelled = labelled || markerLabel.MatchString(l)
	}
	if !labelled {
		return nil, false, nil
	}
	if strings.ContainsAny(text, "$`") {
		return nil, true, fmt.Errorf("%w: %q holds a shell expansion", ErrMarker, text)
	}
	var items []int
	for _, l := range lines {
		loc := markerLabel.FindStringIndex(l)
		if loc == nil {
			return nil, true, fmt.Errorf("%w: %q mixes Risk lines with other text", ErrMarker, text)
		}
		got, err := markerLine(outsideParens(l[loc[1]:]))
		if err != nil {
			return nil, true, fmt.Errorf("%w: %q %s", ErrMarker, text, err)
		}
		for _, v := range got {
			if !slices.Contains(items, v) {
				items = append(items, v)
			}
		}
	}
	slices.Sort(items)
	return items, true, nil
}

// markerLine reads the value of one Risk line, parenthesised reasons removed: nil for none.
func markerLine(value string) ([]int, error) {
	if loc := noneWord.FindStringIndex(value); loc != nil {
		if markerExtra.MatchString(value[loc[1]:]) {
			return nil, errors.New("declares none and an item")
		}
		return nil, nil
	}
	if markerRange.MatchString(value) {
		return nil, errors.New("names a range or a fraction, not items")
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
			return nil, fmt.Errorf("names item %s, outside 1 to 6", n)
		}
		items = append(items, v)
	}
	if len(items) == 0 {
		return nil, errors.New("names neither none nor an item")
	}
	return items, nil
}
