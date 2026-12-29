package capture

import (
	"image"
	"image/draw"
	"strings"
	"testing"
)

func TestLaidTextFitsItsWidthAndKeepsEveryWord(t *testing.T) {
	fs := newReadingFaces()
	const width = 600
	long := strings.Repeat("palabras y `código en línea` con **negrita** ", 8) + strings.Repeat("x", 300) + "\n\n- " +
		strings.Repeat("item ", 60) + "\n\n```\n" + strings.Repeat("code ", 60) + "\n```"
	passages := parseAnswer(long)
	laid := fs.lay(passages, width)
	var got, want strings.Builder
	last := -1
	for _, r := range laid.rows {
		for _, p := range r.pieces {
			if p.x+p.width > width {
				t.Errorf("%q ends at %d, past %d", p.text, p.x+p.width, width)
			}
			got.WriteString(p.text)
		}
		if r.y < last || r.y+readingLine*scale > laid.height {
			t.Errorf("a row at %d follows one at %d in a text %d high", r.y, last, laid.height)
		}
		last = r.y
	}
	for _, p := range passages {
		want.WriteString(p.marker + p.plain())
	}
	squeeze := func(s string) string { return strings.Join(strings.Fields(s), "") }
	if squeeze(got.String()) != squeeze(want.String()) {
		t.Errorf("laid out as\n%s\nwant\n%s", got.String(), want.String())
	}
}

func drawn(text string) *image.NRGBA {
	fs := newReadingFaces()
	laid := fs.lay(hiddenAnswer(text), 1200)
	img := image.NewNRGBA(image.Rect(0, 0, 1200, laid.height))
	draw.Draw(img, img.Rect, image.NewUniform(colorAt(palette.bg)), image.Point{}, draw.Src)
	laid.draw(img, fs, image.Point{}, colorAt(palette.fg))
	return img
}

func TestDrawnAnswerTellsItsStylesApart(t *testing.T) {
	plain, bold, code := drawn("word"), drawn("**word**"), drawn("`word`")
	ink := func(img *image.NRGBA) int { return inkIn(img, img.Rect).Dx() }
	if ink(bold) <= ink(plain) {
		t.Errorf("bold is %d wide, plain %d", ink(bold), ink(plain))
	}
	if countIn(code, code.Rect, colorAt(palette.code)) == 0 || countIn(plain, plain.Rect, colorAt(palette.code)) != 0 {
		t.Error("only code gets a box")
	}
	block := drawn("```\na\n\nb\n```")
	if n := countIn(block, image.Rect(600, 0, 601, block.Rect.Max.Y), colorAt(palette.code)); n != block.Rect.Max.Y {
		t.Errorf("a code block's box covers %d of %d rows, blank line included", n, block.Rect.Max.Y)
	}
}

func TestDrawnAnswerHoldsNothingOfASecret(t *testing.T) {
	if a, b := drawn("password: a"), drawn("password: "+strings.Repeat("b", 40)); string(a.Pix) != string(b.Pix) {
		t.Error("two secrets give two images")
	}
}

func TestReadingFaceBorrowsWhatItLacks(t *testing.T) {
	a, b := drawn("▲"), drawn("▓")
	if string(a.Pix) == string(b.Pix) {
		t.Error("characters outside the reading typeface are drawn as the same empty box")
	}
}
