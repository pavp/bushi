package capture

import (
	"slices"
	"strings"
	"testing"
)

func texts(lines []Line) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Text())
	}
	return out
}

func TestWrapBreaksAtWordsAndIndentsTheRest(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     []string
	}{
		{"fits", "0123456789", []string{"0123456789"}},
		{"word", "one two three four", []string{"one two", "  three", "  four"}},
		{"own indent kept", "  a bbb ccc", []string{"  a bbb", "    ccc"}},
		{"no space", "abcdefghijklm", []string{"abcdefghij", "  klm"}},
		{"wide cells", "界界界界界界", []string{"界界界界界", "  界"}},
		{"trailing spaces", "0123456789   ", []string{"0123456789"}},
		{"deep indent", "        abcdef", []string{"        ab", "  cdef"}},
		{"indent past the width", "            abc", []string{"  abc"}},
		{"only spaces", "            ", []string{"          "}},
		{"empty", "", []string{""}},
	} {
		got := texts(wrap(Parse([]byte(tc.in)).Lines[0], 10))
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: wrap(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestWrapKeepsStyles(t *testing.T) {
	rows := wrap(Parse([]byte("one \x1b[31mtwo three\x1b[0m")).Lines[0], 8)
	last := rows[len(rows)-1]
	if got := last[len(last)-1]; got.Text != "e" || got.Style.FG == nil {
		t.Errorf("last cell = %+v, want a red e", got)
	}
}

func TestRenderHasTwoWidths(t *testing.T) {
	long := Grid{Lines: Parse([]byte(strings.Repeat("word ", 60))).Lines}
	short := Parse([]byte("ok"))
	for _, g := range []Grid{short, long} {
		if w := Render(Card{Command: "x", Grid: g}).Bounds().Dx(); w != 2*760 {
			t.Errorf("a card alone is %d px wide, want 1520", w)
		}
	}
	narrow, wide := Render(Card{Command: "x", Grid: short, Cols: pairColumns}), Render(Card{Command: strings.Repeat("arg ", 40), Grid: short, Cols: pairColumns})
	if narrow.Bounds().Dx() != wide.Bounds().Dx() || narrow.Bounds().Dx() >= 1520 {
		t.Errorf("paired cards are %d and %d px wide, want one width under 1520", narrow.Bounds().Dx(), wide.Bounds().Dx())
	}
	if wide.Bounds().Dy() <= narrow.Bounds().Dy() {
		t.Errorf("a long command is not wrapped onto more rows")
	}
}

func TestRenderMarksEveryRowOfAWrappedLine(t *testing.T) {
	img, l := render(t, Card{Command: "x", Grid: Parse([]byte("same\n" + strings.Repeat("word ", 30) + "\nsame")), Bands: map[int]Band{1: Added}})
	for row, want := range map[int]uint32{1: palette.bg, 2: palette.added, 3: palette.added, 4: palette.bg} {
		r := l.row(row)
		if got := img.NRGBAAt(l.card.Min.X+l.border+1, (r.Min.Y+r.Max.Y)/2); got != colorAt(want) {
			t.Errorf("row %d edge = %v, want %06x", row, got, want)
		}
	}
}

func TestDiffCardsEqualSizeWhenOneSideWraps(t *testing.T) {
	p := DiffCards(Card{Command: "x"}, []byte("a\nb"), []byte(strings.Repeat("word ", 60)))
	if b, a := Render(p.Before).Bounds(), Render(p.After).Bounds(); b != a {
		t.Errorf("before is %v, after is %v, want the same size", b.Size(), a.Size())
	}
	if len(p.After.Bands) != 1 {
		t.Errorf("after counts %d changed lines, want the 1 the command printed", len(p.After.Bands))
	}
}
