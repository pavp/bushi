package capture

import (
	"bytes"
	"image"
	"strings"
	"testing"
)

// veils are the ways a hidden secret reaches an image: a panel's bar and body, a browser's bar and a terminal.
func veils(t *testing.T, secret string) map[string]*image.NRGBA {
	t.Helper()
	saved := "HTTP/1.1 200 OK\nSet-Cookie: sid=" + secret + "\n\n" + `{"token":"` + secret + `","next":"/a?token=` + secret + `"}`
	return map[string]*image.NRGBA{
		"panel":    Render(RequestCard(request(t, "GET /a?token="+secret+"&b=1", "", saved), []string{"set-cookie"})),
		"browser":  Frame(Shot{Image: page(400, 50), Path: "/a?token=" + secret, Published: 400}),
		"terminal": Render(Card{Command: "login --token " + redacted, Grid: Parse([]byte("token: " + redacted))}),
	}
}

func TestVeilHoldsNothingOfTheSecret(t *testing.T) {
	short, long := veils(t, "a1"), veils(t, strings.Repeat("Zq9-", 20))
	for name, img := range short {
		if !bytes.Equal(img.Pix, long[name].Pix) {
			t.Errorf("%s: two secrets give two images", name)
		}
	}
}

func TestVeilReplacesTheMark(t *testing.T) {
	card := func(text string) (*image.NRGBA, layout) {
		return render(t, Card{Title: "x", Grid: Parse([]byte(text))})
	}
	hidden, l := card("a " + redacted + " b")
	spaced, _ := card("a " + strings.Repeat(" ", 10) + " b")
	for col := range 14 {
		same := true
		box := l.cell(1, col)
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				same = same && hidden.NRGBAAt(x, y) == spaced.NRGBAAt(x, y)
			}
		}
		if inside := col >= 2 && col < 12; inside && (same || inCell(hidden, l, 1, col, colorAt(palette.fg)) != 0) {
			t.Errorf("column %d of the mark shows nothing, or a letter", col)
		} else if (col == 0 || col == 13) && !same {
			t.Errorf("the blur reaches the text of column %d", col)
		}
	}
	// Whole letters would leave pixels of the ink itself; a blur leaves none.
	if n := countIn(hidden, l.row(1), colorAt(palette.veil)); n != 0 {
		t.Errorf("%d pixels of a sharp letter are drawn", n)
	}
}

func TestVeilSurvivesALineBreak(t *testing.T) {
	img, l := render(t, Card{Title: "x", Grid: Parse([]byte(strings.Repeat("-", soloColumns-4) + redacted + "."))})
	plain, _ := render(t, Card{Title: "x", Grid: Parse([]byte(strings.Repeat("-", soloColumns-4) + strings.Repeat("-", 10) + "."))})
	if img.Rect != plain.Rect {
		t.Errorf("a broken mark takes %v, want the %v of any text", img.Rect, plain.Rect)
	}
	if n := countIn(img, l.row(2), colorAt(palette.veil)); n != 0 || inCell(img, l, 2, 3, colorAt(palette.fg)) != 0 {
		t.Errorf("part of the mark is drawn as letters after a line break")
	}
}
