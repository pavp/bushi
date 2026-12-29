package capture

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Pair is a before and an after card of one command, the same size, changed lines marked.
type Pair struct {
	Before, After Card
	// SideBySide is false when a card is wider than pairColumns, so the pair stacks.
	SideBySide bool
}

// DiffCards compares two outputs line by line, under head's command or title, text and colors alike: a line only one side has
// is marked Changed on that side, or Failed when the command printed it all in red.
func DiffCards(head Card, before, after []byte) Pair {
	b, a := Parse(before), Parse(after)
	bOnly, aOnly := diffLines(b.Lines, a.Lines)
	p := Pair{
		Before: Card{Command: head.Command, Title: head.Title, Grid: b, Bands: bands(b, bOnly)},
		After:  Card{Command: head.Command, Title: head.Title, Grid: a, Bands: bands(a, aOnly)},
	}
	rows := max(len(b.Lines), len(a.Lines))
	for _, c := range []*Card{&p.Before, &p.After} {
		for len(c.Grid.Lines) < rows {
			c.Grid.Lines = append(c.Grid.Lines, nil)
		}
	}
	widest := max(promptLine(p.Before).Width(), b.Width(), a.Width())
	p.SideBySide = widest <= pairColumns
	cols := soloColumns
	if p.SideBySide {
		cols = pairColumns
	}
	height := max(outputRows(p.Before.Grid, cols), outputRows(p.After.Grid, cols))
	for _, c := range []*Card{&p.Before, &p.After} {
		c.Cols, c.Rows = cols, height
	}
	return p
}

// diffLines reports, per side, which lines are outside a longest common subsequence of the two.
func diffLines(x, y []Line) (xOnly, yOnly []bool) {
	kx, ky := keys(x), keys(y)
	// lcs[i][j] is the common length of kx[i:] and ky[j:].
	lcs := make([][]int, len(kx)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(ky)+1)
	}
	for i := len(kx) - 1; i >= 0; i-- {
		for j := len(ky) - 1; j >= 0; j-- {
			if kx[i] == ky[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	xOnly, yOnly = make([]bool, len(kx)), make([]bool, len(ky))
	i, j := 0, 0
	for i < len(kx) || j < len(ky) {
		switch {
		case i < len(kx) && j < len(ky) && kx[i] == ky[j]:
			i, j = i+1, j+1
		case j == len(ky) || i < len(kx) && lcs[i+1][j] >= lcs[i][j+1]:
			xOnly[i] = true
			i++
		default:
			yOnly[j] = true
			j++
		}
	}
	return xOnly, yOnly
}

func keys(lines []Line) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		var b strings.Builder
		for _, c := range l {
			fmt.Fprintf(&b, "%s\x00%v\x00", c.Text, c.Style)
		}
		out[i] = b.String()
	}
	return out
}

func bands(g Grid, only []bool) map[int]Band {
	out := map[int]Band{}
	for i, changed := range only {
		switch {
		case !changed:
		case errorLine(g.Lines[i]):
			out[i] = Failed
		default:
			out[i] = Changed
		}
	}
	return out
}

// errorLine reports a line whose every visible character is red, the way commands print their errors.
func errorLine(l Line) bool {
	seen := false
	for _, c := range l {
		if strings.TrimSpace(c.Text) == "" {
			continue
		}
		switch c.Style.FG {
		case ansi.BasicColor(1), ansi.BasicColor(9), ansi.IndexedColor(1), ansi.IndexedColor(9):
			seen = true
		default:
			return false
		}
	}
	return seen
}
