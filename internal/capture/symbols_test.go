package capture

import (
	"bytes"
	"image"
	"testing"
)

// inkIn is the box of the pixels of one text cell that are not background.
func inkIn(img *image.NRGBA, r image.Rectangle) image.Rectangle {
	var ink image.Rectangle
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.NRGBAAt(x, y) != colorAt(palette.bg) {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return ink
}

func TestRoundedCornersMeetTheLinesBesideThem(t *testing.T) {
	img, l := render(t, Card{Command: "x", Grid: Parse([]byte("╭─╮\n│ │\n╰─╯"))})
	ink := func(row, col int) image.Rectangle { return inkIn(img, l.cell(row, col)) }
	across, down := ink(1, 1), ink(2, 0)
	left, right := l.cell(1, 0), l.cell(1, 2)
	for name, c := range map[string]struct {
		got        image.Rectangle
		top, start bool
	}{
		"╭": {ink(1, 0), true, true}, "╮": {ink(1, 2), true, false}, "╰": {ink(3, 0), false, true}, "╯": {ink(3, 2), false, false},
	} {
		if c.got.Empty() {
			t.Errorf("%s draws nothing", name)
			continue
		}
		if c.start && c.got.Max.X != left.Max.X || !c.start && c.got.Min.X != right.Min.X {
			t.Errorf("%s spans x %d-%d, so it does not touch the line beside it", name, c.got.Min.X, c.got.Max.X)
		}
		if c.start && c.got.Min.X != down.Min.X || !c.start && c.got.Max.X != ink(2, 2).Max.X {
			t.Errorf("%s spans x %d-%d, not in line with the side", name, c.got.Min.X, c.got.Max.X)
		}
		if c.top && c.got.Min.Y != across.Min.Y || !c.top && c.got.Max.Y != ink(3, 1).Max.Y {
			t.Errorf("%s spans y %d-%d, not in line with the edge", name, c.got.Min.Y, c.got.Max.Y)
		}
	}
	corner := image.Pt(down.Min.X, across.Min.Y)
	if img.NRGBAAt(corner.X, corner.Y) != colorAt(palette.bg) {
		t.Errorf("╭ is drawn with a square corner")
	}
}

func TestSymbolsTheFontLacksAreNotDrawnAsEmptyBoxes(t *testing.T) {
	pix := func(s string) []byte { return Render(Card{Grid: Parse([]byte(s + " ok"))}).Pix }
	tofu, blank := pix("\uE000"), pix(" ")
	seen := map[string]string{}
	for _, s := range []string{"╭", "╮", "╰", "╯", "▸", "▶", "◂", "◀", "▾", "▴"} {
		got := pix(s)
		if bytes.Equal(got, tofu) || bytes.Equal(got, blank) {
			t.Errorf("%s is drawn as an empty box or not at all", s)
		}
		if other, ok := seen[string(got)]; ok {
			t.Errorf("%s is drawn as %s", s, other)
		}
		seen[string(got)] = s
	}
	for s, drawn := range map[string]string{"❯": "›", "❮": "‹", "⏺": "●"} {
		if bytes.Equal(pix(drawn), tofu) || !bytes.Equal(pix(s), pix(drawn)) {
			t.Errorf("%s is not drawn as %s", s, drawn)
		}
	}
}

func TestDrawnSymbolsKeepTheCellsColor(t *testing.T) {
	img, l := render(t, Card{Command: "x", Grid: Parse([]byte("\x1b[31m▶╭\x1b[0m"))})
	for col := range 2 {
		if inCell(img, l, 1, col, colorAt(palette.ansi[1])) == 0 {
			t.Errorf("symbol %d lost its red", col)
		}
	}
}
