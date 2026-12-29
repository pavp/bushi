package capture

import (
	_ "embed"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

var (
	//go:embed fonts/Inter-Regular.ttf
	readingTTF []byte
	//go:embed fonts/Inter-Bold.ttf
	readingBoldTTF []byte
)

// Reading measures at 1x.
const (
	readingFont  = 14
	codeFont     = 12.5
	labelFont    = 12
	readingLine  = 22
	passageGap   = 10
	codePad      = 5
	codeBlockPad = 10
	itemIndent   = 20
)

// typeface is a font and its fallback, which draws the characters it lacks.
type typeface struct {
	font *opentype.Font
	face font.Face
	next *typeface
}

// readingFaces are the typefaces text is read in: regular, bold, code and bold code.
type readingFaces [4]*typeface

var readingFonts = sync.OnceValue(func() [2]*opentype.Font {
	var fs [2]*opentype.Font
	for i, ttf := range [][]byte{readingTTF, readingBoldTTF} {
		f, err := opentype.Parse(ttf)
		if err != nil {
			panic("capture: embedded Inter font: " + err.Error())
		}
		fs[i] = f
	}
	return fs
})

func newReadingFaces() readingFaces {
	open := func(f *opentype.Font, size float64, next *typeface) *typeface {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size * scale, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			panic("capture: reading face: " + err.Error())
		}
		return &typeface{f, face, next}
	}
	mono := fonts()
	var out readingFaces
	for i := range 2 {
		out[2+i] = open(mono[i], codeFont, open(readingFonts()[i], codeFont, nil))
		out[i] = open(readingFonts()[i], readingFont, out[2+i])
	}
	return out
}

func (fs readingFaces) of(s textStyle) *typeface {
	i := 0
	if s.bold {
		i = 1
	}
	if s.code {
		i += 2
	}
	return fs[i]
}

// set measures text from the point at, and draws it when dst is not nil.
func (t *typeface) set(dst draw.Image, at fixed.Point26_6, ink color.Color, text string) fixed.Int26_6 {
	var buf sfnt.Buffer
	d := font.Drawer{Dst: dst, Src: image.NewUniform(ink), Dot: at}
	has := func(t *typeface, r rune) bool {
		i, err := t.font.GlyphIndex(&buf, r)
		return err == nil && i != 0
	}
	runes := []rune(text)
	for start := 0; start < len(runes); {
		use := t
		if !has(t, runes[start]) && t.next != nil && has(t.next, runes[start]) {
			use = t.next
		}
		end := start + 1
		for end < len(runes) && (has(t, runes[end]) || t.next == nil || !has(t.next, runes[end])) == (use == t) {
			end++
		}
		d.Face = use.face
		if part := string(runes[start:end]); dst != nil {
			d.DrawString(part)
		} else {
			d.Dot.X += d.MeasureString(part)
		}
		start = end
	}
	return d.Dot.X - at.X
}

// piece is a run of one style in a row, x pixels from the row's start.
type piece struct {
	text     string
	style    textStyle
	x, width int
}

// textRow is one row of set text, y pixels from the top of the text.
type textRow struct {
	y      int
	pieces []piece
	// block marks a code block's rows, which share one background.
	block bool
}

// setText is text laid out in rows, ready to draw.
type setText struct {
	rows   []textRow
	width  int
	height int
}

// veilWidth is the room a hidden secret takes, the same for any.
func (fs readingFaces) veilWidth() int { return fs[3].set(nil, fixed.Point26_6{}, nil, filler).Ceil() }

// pieces joins the glyphs of a row into runs of one style, placed from left; inline code gets padding.
func (fs readingFaces) pieces(row []glyph, left int, block bool) (out []piece, end int) {
	x := left
	for start := 0; start < len(row); {
		next := start + 1
		for next < len(row) && row[next].style == row[start].style {
			next++
		}
		p := piece{text: standIns.Replace(plainText(row[start:next])), style: row[start].style, x: x}
		switch {
		case p.style.veiled:
			p.width = strings.Count(p.text, redacted) * fs.veilWidth()
		default:
			p.width = fs.of(p.style).set(nil, fixed.Point26_6{}, nil, p.text).Ceil()
		}
		if p.style.code && !block {
			p.width += 2 * codePad * scale
		}
		x += p.width
		out, start = append(out, p), next
	}
	return out, x
}

// lay sets passages in rows no wider than width pixels.
func (fs readingFaces) lay(passages []passage, width int) setText {
	out := setText{width: width}
	y := 0
	for i, p := range passages {
		if i > 0 {
			y += passageGap * scale
			if p.marker != "" && passages[i-1].marker != "" {
				y -= passageGap * scale * 3 / 5
			}
		}
		left, right := 0, width
		if p.block {
			y += codeBlockPad * scale
			left, right = codeBlockPad*scale, width-codeBlockPad*scale
		}
		if p.marker != "" {
			left = min(p.level, 6) * itemIndent * scale
			marker, end := fs.pieces(styled(p.marker, textStyle{}), left, false)
			left = max(left+itemIndent*scale, end+6*scale)
			out.rows = append(out.rows, textRow{y: y, pieces: marker})
		}
		for _, row := range fs.breakRows(p.text, right-left, p.block) {
			pieces, _ := fs.pieces(row, left, p.block)
			out.rows = append(out.rows, textRow{y: y, pieces: pieces, block: p.block})
			y += readingLine * scale
		}
		if p.block {
			y += codeBlockPad * scale
		}
	}
	out.height = y
	return out
}

// breakRows splits text at its line ends and where a row would pass width: between words, or inside one longer than a row.
func (fs readingFaces) breakRows(text []glyph, width int, block bool) [][]glyph {
	fits := func(row []glyph) bool {
		_, end := fs.pieces(row, 0, block)
		return end <= width
	}
	var rows [][]glyph
	var row []glyph
	for _, w := range words(text) {
		switch {
		case w[0].r == '\n':
			rows, row = append(rows, row), nil
			continue
		case fits(append(row[:len(row):len(row)], w...)):
			row = append(row, w...)
			continue
		case isSpace(w):
			// The space a row breaks at is not drawn.
			rows, row = append(rows, row), nil
			continue
		}
		if len(row) > 0 && !isSpace(row) {
			rows, row = append(rows, row), nil
		}
		for !w[0].style.veiled && !fits(append(row[:len(row):len(row)], w...)) {
			n := 1
			for n < len(w) && !w[n].style.veiled && fits(append(row[:len(row):len(row)], w[:n+1]...)) {
				n++
			}
			rows, row, w = append(rows, append(row, w[:n]...)), nil, w[n:]
			if len(w) == 0 {
				break
			}
		}
		row = append(row, w...)
	}
	return append(rows, row)
}

// drawLabel draws a small muted word with its top left corner at the point at.
func drawLabel(img *image.NRGBA, at image.Point, text string) {
	face, err := opentype.NewFace(readingFonts()[0], &opentype.FaceOptions{Size: labelFont * scale, DPI: 72})
	if err != nil {
		panic("capture: label face: " + err.Error())
	}
	d := font.Drawer{Dst: img, Src: image.NewUniform(colorAt(palette.muted)), Face: face, Dot: fixed.P(at.X, at.Y+face.Metrics().Ascent.Round())}
	d.DrawString(text)
}

func isSpace(w []glyph) bool { return strings.TrimSpace(plainText(w)) == "" }

// words splits text into words, runs of spaces, line ends and hidden secrets.
func words(text []glyph) [][]glyph {
	const (
		word = iota
		space
		end
		veil
	)
	kind := func(g glyph) int {
		switch {
		case g.style.veiled:
			return veil
		case g.r == '\n':
			return end
		case unicode.IsSpace(g.r) && g.r != '\u00a0':
			return space
		}
		return word
	}
	var out [][]glyph
	for start := 0; start < len(text); {
		k, next := kind(text[start]), start+1
		for next < len(text) && k != end && kind(text[next]) == k {
			next++
		}
		out, start = append(out, text[start:next]), next
	}
	return out
}

// draw draws the text with its top left corner at the point at.
func (s setText) draw(img *image.NRGBA, fs readingFaces, at image.Point, ink color.NRGBA) {
	m := fs[0].face.Metrics()
	ascent := (readingLine*scale-(m.Ascent+m.Descent).Round())/2 + m.Ascent.Round()
	for i, r := range s.rows {
		y := at.Y + r.y
		if r.block && (i == 0 || !s.rows[i-1].block || s.rows[i-1].y+readingLine*scale < r.y) {
			last := i
			for last+1 < len(s.rows) && s.rows[last+1].block && s.rows[last+1].y == s.rows[last].y+readingLine*scale {
				last++
			}
			pad := codeBlockPad * scale
			fillRounded(img, image.Rect(at.X, y-pad, at.X+s.width, at.Y+s.rows[last].y+readingLine*scale+pad), 6*scale, colorAt(palette.code))
		}
		for _, p := range r.pieces {
			x := at.X + p.x
			switch {
			case p.style.veiled:
				for range strings.Count(p.text, redacted) {
					drawVeil(img, image.Pt(x, y+ascent), fs[3].face, len(filler), scale, colorAt(palette.veil))
					x += fs.veilWidth()
				}
			case p.style.code:
				if !r.block {
					fillRounded(img, image.Rect(x, y+2*scale, x+p.width, y+(readingLine-2)*scale), 4*scale, colorAt(palette.code))
					x += codePad * scale
				}
				fs.of(p.style).set(img, fixed.P(x, y+ascent), colorAt(palette.codeInk), p.text)
			default:
				fs.of(p.style).set(img, fixed.P(x, y+ascent), ink, p.text)
			}
		}
	}
}
