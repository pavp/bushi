package capture

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"testing"
)

const pixelsDigest = "e115d2e636c1a717a5ed888875051993086436a5b53286422167bd1a7481175e"

func render(t *testing.T, c Card) (*image.NRGBA, layout) {
	t.Helper()
	img := Render(c)
	return img, newLayout(c)
}

// inCell counts the pixels of the cell at row, col (row 0 is the command line) that are exactly want.
func inCell(img *image.NRGBA, l layout, row, col int, want color.NRGBA) int {
	n := 0
	r := l.cell(row, col)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.NRGBAAt(x, y) == want {
				n++
			}
		}
	}
	return n
}

func TestRenderSizeFollowsGridAt2x(t *testing.T) {
	// An empty command keeps the prompt line ("$ ") no wider than the output.
	small, l := render(t, Card{Grid: Parse([]byte("ab\ncd"))})
	wide, _ := render(t, Card{Grid: Parse([]byte("abcdef\ncd\nef"))})
	if l.cellW < 14 {
		t.Fatalf("cell width = %d px, want at least 14 at 2x", l.cellW)
	}
	if dx := wide.Bounds().Dx() - small.Bounds().Dx(); dx != 4*l.cellW {
		t.Errorf("4 more columns widen the card by %d px, want %d", dx, 4*l.cellW)
	}
	if dy := wide.Bounds().Dy() - small.Bounds().Dy(); dy != l.lineH {
		t.Errorf("1 more line makes the card taller by %d px, want %d", dy, l.lineH)
	}
}

func TestRenderCommandWidensCard(t *testing.T) {
	img, l := render(t, Card{Command: "go test ./internal/capture/", Grid: Parse([]byte("ok"))})
	if l.cols != len("$ go test ./internal/capture/") {
		t.Errorf("columns = %d, want the command line's width", l.cols)
	}
	if inCell(img, l, 0, 2, colorAt(palette.fg)) == 0 {
		t.Errorf("command line has no text in the default color")
	}
}

func TestRenderTitleLine(t *testing.T) {
	titled, l := render(t, Card{Title: "Plan the export", Grid: Parse([]byte("ok"))})
	if l.cols != len("> Plan the export") {
		t.Errorf("columns = %d, want the title line's width", l.cols)
	}
	if inCell(titled, l, 0, 0, colorAt(palette.prompt)) == 0 || inCell(titled, l, 0, 2, colorAt(palette.fg)) == 0 {
		t.Errorf("title line lacks a muted sign or the title in the default color")
	}
	command, _ := render(t, Card{Command: "Plan the export", Grid: Parse([]byte("ok"))})
	sign := l.cell(0, 0)
	if bytes.Equal(titled.SubImage(sign).(*image.NRGBA).Pix, command.SubImage(sign).(*image.NRGBA).Pix) {
		t.Errorf("a titled card draws the same sign as a command card")
	}
}

func TestRenderTransparentMarginAndRoundedCorner(t *testing.T) {
	img, l := render(t, Card{Command: "x", Grid: Parse([]byte("abc"))})
	if a := img.NRGBAAt(0, 0).A; a != 0 {
		t.Errorf("margin alpha = %d, want 0", a)
	}
	card := l.card
	if a := img.NRGBAAt(card.Min.X, card.Min.Y).A; a != 0 {
		t.Errorf("card corner alpha = %d, want 0 (rounded)", a)
	}
	mid := image.Pt((card.Min.X+card.Max.X)/2, card.Max.Y-l.pad/2)
	if got := img.NRGBAAt(mid.X, mid.Y); got != colorAt(palette.bg) {
		t.Errorf("card inside = %v, want the card background", got)
	}
}

func TestRenderStraightEdgesOpaque(t *testing.T) {
	img, l := render(t, Card{Command: "x", Grid: Parse([]byte("abc\ndef"))})
	mid := (l.card.Min.Y + l.card.Max.Y) / 2
	for _, x := range []int{l.card.Min.X, l.card.Max.X - 1} {
		if got := img.NRGBAAt(x, mid); got != colorAt(palette.border) {
			t.Errorf("frame edge at x=%d = %v, want the opaque border color", x, got)
		}
	}
	if got := img.NRGBAAt(l.card.Min.X+l.border, mid); got != colorAt(palette.bg) {
		t.Errorf("first pixel inside the frame = %v, want the background", got)
	}
}

func TestRenderOddInputsDoNotPanic(t *testing.T) {
	if b := Render(Card{}).Bounds(); b.Empty() {
		t.Errorf("an empty card renders empty")
	}
	img, l := render(t, Card{Command: "x", Grid: Parse([]byte("界\nok")), Bands: map[int]Band{-1: Changed, 99: Failed, 1: Changed}})
	r := l.row(1)
	if got := img.NRGBAAt(l.card.Min.X+l.border+1, (r.Min.Y+r.Max.Y)/2); got != colorAt(palette.bg) {
		t.Errorf("line 0 edge = %v, want no band from out-of-range indices", got)
	}
}

func TestRenderColorsAndAttributes(t *testing.T) {
	img, l := render(t, Card{Command: "x", Grid: Parse([]byte(
		"\x1b[31m█\x1b[0m" + // red foreground
			"\x1b[44m \x1b[0m" + // blue background
			"\x1b[38;2;1;2;3m█\x1b[0m" + // true color
			"\x1b[7m \x1b[0m" + // reverse: default fg as background
			"\x1b[2m█\x1b[0m" + // dim
			"\x1b[38;5;196m█"))}) // 256-color red
	if inCell(img, l, 1, 0, colorAt(palette.ansi[1])) == 0 {
		t.Errorf("red cell has no palette red")
	}
	if inCell(img, l, 1, 1, colorAt(palette.ansi[4])) == 0 {
		t.Errorf("blue background cell has no palette blue")
	}
	if inCell(img, l, 1, 2, color.NRGBA{1, 2, 3, 0xff}) == 0 {
		t.Errorf("true color cell lost its color")
	}
	if inCell(img, l, 1, 3, colorAt(palette.fg)) == 0 {
		t.Errorf("reversed cell has no default-foreground background")
	}
	if n := inCell(img, l, 1, 4, colorAt(palette.fg)); n != 0 {
		t.Errorf("dim cell has %d full-strength pixels, want none", n)
	}
	if inCell(img, l, 1, 4, blend(palette.fg, palette.bg, dimMix)) == 0 {
		t.Errorf("dim cell is not drawn in the dimmed color")
	}
	if inCell(img, l, 1, 5, color.NRGBA{0xff, 0, 0, 0xff}) == 0 {
		t.Errorf("256-color cell lost its color")
	}
}

func TestRenderBoldUsesBoldFace(t *testing.T) {
	ink := func(s string) int {
		img, l := render(t, Card{Command: "x", Grid: Parse([]byte(s))})
		bg, n := colorAt(palette.bg), 0
		r := l.cell(1, 0)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if img.NRGBAAt(x, y) != bg {
					n++
				}
			}
		}
		return n
	}
	if regular, bold := ink("W"), ink("\x1b[1mW"); bold <= regular {
		t.Errorf("bold W inks %d px, regular %d, want bold heavier", bold, regular)
	}
}

func TestRenderBands(t *testing.T) {
	img, l := render(t, Card{Command: "x", Grid: Parse([]byte("same\nchanged\nfailed")), Bands: map[int]Band{1: Changed, 2: Failed}})
	accent := func(line int) color.NRGBA {
		r := l.row(line + 1)
		return img.NRGBAAt(l.card.Min.X+l.border+1, (r.Min.Y+r.Max.Y)/2)
	}
	if got := accent(0); got != colorAt(palette.bg) {
		t.Errorf("unmarked line edge = %v, want the background", got)
	}
	if got := accent(1); got != colorAt(palette.amber) {
		t.Errorf("changed line edge = %v, want amber", got)
	}
	if got := accent(2); got != colorAt(palette.red) {
		t.Errorf("failed line edge = %v, want red", got)
	}
	r := l.row(2)
	tint := img.NRGBAAt(l.card.Max.X-l.pad, (r.Min.Y+r.Max.Y)/2)
	if tint != blend(palette.amber, palette.bg, bandMix) {
		t.Errorf("changed line tint = %v, want amber over the background", tint)
	}
}

// TestRenderPixelsDigest pins the pixels of one card, so a run on another system (CI runs Linux) shows
// whether captures render the same there. A deliberate change to the card's look updates the digest.
func TestRenderPixelsDigest(t *testing.T) {
	c := Card{Command: "bushi task status", Grid: Parse([]byte("Task demo\n  \x1b[32m[x]\x1b[0m T1 \x1b[1mparse\x1b[0m \x1b[2mdim\x1b[0m\n\x1b[31merror: over budget\x1b[0m")), Bands: map[int]Band{1: Changed, 2: Failed}}
	sum := sha256.Sum256(Render(c).Pix)
	if got := hex.EncodeToString(sum[:]); got != pixelsDigest {
		t.Errorf("pixel digest = %s, want %s", got, pixelsDigest)
	}
}

func TestRenderIsDeterministicPNG(t *testing.T) {
	c := Card{Command: "bushi task status", Grid: Parse([]byte("\x1b[32mok\x1b[0m 3 of 3\n界 wide"))}
	var a, b bytes.Buffer
	if err := png.Encode(&a, Render(c)); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&b, Render(c)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Errorf("two renders of the same card differ")
	}
}

func TestRenderDrawsRunnerMarks(t *testing.T) {
	pix := func(s string) []byte { return Render(Card{Grid: Parse([]byte(s + " ok"))}).Pix }
	tofu := pix("\uE000")
	for _, tc := range []struct{ mark, drawn string }{{"✓", "✓"}, {"✔", "✓"}, {"✗", "✗"}, {"✘", "✗"}, {"✖", "✗"}, {"❯", "❯"}, {"❮", "❮"}, {"⏺", "●"}} {
		if bytes.Equal(pix(tc.drawn), tofu) {
			t.Fatalf("%q itself is missing from the font", tc.drawn)
		}
		if !bytes.Equal(pix(tc.mark), pix(tc.drawn)) {
			t.Errorf("%q is not drawn as %q", tc.mark, tc.drawn)
		}
	}
	for _, tc := range []struct{ mark, other string }{{"✓", "√"}, {"✗", "×"}, {"❯", "›"}} {
		if bytes.Equal(pix(tc.mark), pix(tc.other)) {
			t.Errorf("%q is drawn as the look-alike %q", tc.mark, tc.other)
		}
	}
}
