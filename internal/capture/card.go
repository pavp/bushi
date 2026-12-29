package capture

import (
	_ "embed"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Band marks a whole line of a card.
type Band int

const (
	// Unmarked leaves a line as the command printed it.
	Unmarked Band = iota
	// Removed marks a line only the before of a pair has.
	Removed
	// Added marks a line only the after of a pair has.
	Added
)

// Card is one terminal card: the command on its first line, then its output.
type Card struct {
	Command string
	// Title replaces the command line for output no command printed, such as a saved answer: a muted
	// ">" sign, unlike the shell's prompt, then the title, and no closing prompt.
	Title string
	// Request replaces both for an HTTP response, drawn as a panel with no prompt.
	Request *Request
	Grid    Grid
	// Bands marks output lines by their index in Grid.Lines.
	Bands map[int]Band
	// Cols is the card's width in columns, soloColumns when zero; longer lines wrap.
	Cols int
	// Rows is the least number of output rows, so the cards of a pair share one height.
	Rows int
	// Exit is the command's exit code, nil when it is not known.
	Exit *int
}

// Sizes at 1x; a card is drawn at scale so it stays sharp on high-density screens.
const (
	scale    = 2
	fontSize = 13
	barFont  = 12
	barPx    = 34
	lineGap  = 1.45
	marginPx = 12
	padPx    = 14
	borderPx = 1
	radiusPx = 10
	accentPx = 2
	dimMix   = 128 // of 256: dim text is halfway between its color and the background
	soloPx   = 760 // the width a pull request shows a card alone at
)

const (
	soloColumns = 88
	// pairColumns is the widest card that still reads at the width a side-by-side pair gets in a PR.
	pairColumns = 48
)

var palette = struct {
	bg, bar, border, fg, strong, muted, prompt, cursor uint32
	removed, removedTint, added, addedTint             uint32
	okTag, okText, badTag, badText                     uint32
	tag, tagText, path, icon, veil                     uint32
	code, codeInk, strip, idle                         uint32
	ansi                                               [16]uint32
}{
	bg: 0x12161a, bar: 0x1b2126, border: 0x333b42, fg: 0xdfe4e6, strong: 0xffffff, muted: 0x87939a,
	prompt: 0x7fd69a, cursor: 0xc9d1d5,
	removed: 0xee8a84, removedTint: 0x2f1d1e, added: 0x6fce90, addedTint: 0x17291f,
	okTag: 0x1d3a2b, okText: 0x8bdba6, badTag: 0x452524, badText: 0xf5a39d,
	tag: 0x2a3238, tagText: 0xb6c0c5, path: 0xaeb8bd, icon: 0x7f8b91, veil: 0xaeb8bd,
	code: 0x242c32, codeInk: 0xa6dcdd, strip: 0x171c21, idle: 0x5d686f,
	ansi: [16]uint32{
		0x59656c, 0xf2948d, 0x7fd69a, 0xe6c37a, 0x8bb8f5, 0xd3a6e8, 0x7dd0d3, 0xc9d1d5,
		0x87939a, 0xffb0a9, 0xa0e8b6, 0xf5d896, 0xabcdfb, 0xe3bff4, 0xa0e3e6, 0xffffff,
	},
}

func colorAt(rgb uint32) color.NRGBA {
	return color.NRGBA{uint8(rgb >> 16), uint8(rgb >> 8), uint8(rgb), 0xff}
}

func mixRGB(a, b color.NRGBA, mix int) color.NRGBA {
	m := func(x, y uint8) uint8 { return uint8((int(x)*mix + int(y)*(256-mix) + 128) / 256) }
	return color.NRGBA{m(a.R, b.R), m(a.G, b.G), m(a.B, b.B), 0xff}
}

var (
	//go:embed fonts/JetBrainsMono-Regular.ttf
	regularTTF []byte
	//go:embed fonts/JetBrainsMono-Bold.ttf
	boldTTF []byte
	//go:embed fonts/JetBrainsMono-Italic.ttf
	italicTTF []byte
	//go:embed fonts/JetBrainsMono-BoldItalic.ttf
	boldItalicTTF []byte
)

// fonts are the embedded JetBrains Mono faces, so a card looks the same on every system.
var fonts = sync.OnceValue(func() [4]*opentype.Font {
	var fs [4]*opentype.Font
	for i, ttf := range [][]byte{regularTTF, boldTTF, italicTTF, boldItalicTTF} {
		f, err := opentype.Parse(ttf)
		if err != nil {
			panic("capture: embedded JetBrains Mono font: " + err.Error())
		}
		fs[i] = f
	}
	return fs
})

// faces opens the four styles at size pixels; a face is not safe for concurrent use, so each render has
// its own.
func faces(size float64) [4]font.Face {
	var out [4]font.Face
	for i, f := range fonts() {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			panic("capture: JetBrains Mono face: " + err.Error())
		}
		out[i] = face
	}
	return out
}

type layout struct {
	cols, head, rows            int
	cellW, lineH, ascent        int
	pad, border, radius, accent int
	card                        image.Rectangle
	size                        image.Point
}

func newLayout(c Card) layout {
	face := faces(fontSize * scale)[0]
	adv, _ := face.GlyphAdvance('0')
	m := face.Metrics()
	l := layout{
		cols:   c.columns(),
		cellW:  adv.Round(),
		lineH:  int(math.Ceil(fontSize * scale * lineGap)),
		pad:    padPx * scale,
		border: borderPx * scale,
		radius: radiusPx * scale,
		accent: accentPx * scale,
	}
	l.ascent = (l.lineH-(m.Ascent+m.Descent).Round())/2 + m.Ascent.Round()
	margin := marginPx * scale
	l.head = len(headRows(c, l.cols))
	l.rows = l.head + max(outputRows(c.Grid, l.cols), c.Rows)
	width := 2*l.pad + l.cols*l.cellW
	if l.cols == soloColumns {
		width = soloPx*scale - 2*margin
	}
	if c.closes() {
		l.rows++
	}
	l.card = image.Rect(margin, margin, margin+width, margin+barPx*scale+2*l.pad+l.rows*l.lineH)
	l.size = l.card.Max.Add(image.Pt(margin, margin))
	return l
}

func (c Card) columns() int {
	if c.Cols == 0 {
		return soloColumns
	}
	return c.Cols
}

// row is the full inner width of a row; row 0 starts the command line.
func (l layout) row(r int) image.Rectangle {
	y := l.card.Min.Y + barPx*scale + l.pad + r*l.lineH
	return image.Rect(l.card.Min.X+l.border, y, l.card.Max.X-l.border, y+l.lineH)
}

// cell is the box of one column of a row.
func (l layout) cell(r, col int) image.Rectangle {
	x := l.card.Min.X + l.pad + col*l.cellW
	y := l.card.Min.Y + barPx*scale + l.pad + r*l.lineH
	return image.Rect(x, y, x+l.cellW, y+l.lineH)
}

// headRows are the rows above the output: the command or the title, none for a request, which its bar names.
func headRows(c Card, cols int) []Line {
	if c.Request != nil {
		return nil
	}
	return wrap(veiled(promptLine(c)), cols)
}

// promptLine is the card's first line: the prompt or a muted sign, then the command or the title on one line.
func promptLine(c Card) Line {
	sign, color, text := "❯", palette.prompt, c.Command
	if c.Title != "" {
		sign, color, text = ">", palette.muted, c.Title
	}
	line := Line{{Text: sign, Width: 1, Style: Style{FG: colorAt(color)}}, {Text: " ", Width: 1}}
	for _, cell := range Parse([]byte(strings.Join(strings.Fields(text), " "))).Lines[0] {
		cell.Style = Style{FG: colorAt(palette.strong), Bold: true}
		line = append(line, cell)
	}
	return line
}

// Render draws c at 2x on a transparent canvas.
func Render(c Card) *image.NRGBA {
	l := newLayout(c)
	fs := faces(fontSize * scale)
	img := image.NewNRGBA(image.Rectangle{Max: l.size})
	fillRounded(img, l.card, l.radius, colorAt(palette.border))
	fillRounded(img, l.card.Inset(l.border), l.radius-l.border, colorAt(palette.bg))
	drawBar(img, l.bar(), l.card.Min.X+l.pad, l.card.Max.X-l.pad, l.radius-l.border, scale, c.label())

	row := 0
	for _, line := range headRows(c, l.cols) {
		drawLine(img, l, fs, row, line)
		row++
	}
	last, marks, tint := row, c.Grid.hasText(), !c.allMarked()
	for i, line := range c.Grid.Lines {
		for _, part := range wrap(veiled(line), l.cols) {
			if marks {
				drawBand(img, l, row, c.Bands[i], tint)
			}
			drawLine(img, l, fs, row, part)
			row++
		}
		if len(line) > 0 {
			last = row
		}
	}
	if c.closes() {
		drawLine(img, l, fs, last, promptLine(Card{})[:1])
		box := l.cell(last, 2)
		draw.Draw(img, image.Rect(box.Min.X, box.Min.Y+3*scale, box.Max.X, box.Max.Y-3*scale), image.NewUniform(colorAt(palette.cursor)), image.Point{}, draw.Src)
	}
	return img
}

// hasText reports whether the output shows anything.
func (g Grid) hasText() bool {
	return slices.ContainsFunc(g.Lines, func(l Line) bool { return strings.TrimSpace(l.Text()) != "" })
}

// allMarked reports whether every line with text is marked; a tint on all of them would say nothing.
func (c Card) allMarked() bool {
	for i, line := range c.Grid.Lines {
		if c.Bands[i] == Unmarked && strings.TrimSpace(line.Text()) != "" {
			return false
		}
	}
	return true
}

func drawBand(img *image.NRGBA, l layout, row int, b Band, tint bool) {
	if b == Unmarked {
		return
	}
	edge, fill := palette.removed, palette.removedTint
	if b == Added {
		edge, fill = palette.added, palette.addedTint
	}
	r := l.row(row)
	if tint {
		draw.Draw(img, r, image.NewUniform(colorAt(fill)), image.Point{}, draw.Src)
	}
	draw.Draw(img, image.Rect(r.Min.X, r.Min.Y, r.Min.X+l.accent, r.Max.Y), image.NewUniform(colorAt(edge)), image.Point{}, draw.Src)
}

func drawLine(img *image.NRGBA, l layout, fs [4]font.Face, r int, line Line) {
	col := 0
	for i, c := range line {
		box := l.cell(r, col)
		if c.Veiled {
			if i == 0 || !line[i-1].Veiled {
				run := 1
				for i+run < len(line) && line[i+run].Veiled && run < len(filler) {
					run++
				}
				drawVeil(img, image.Pt(box.Min.X, box.Min.Y+l.ascent), fs[1], run, scale, colorAt(palette.veil))
			}
			col += c.Width
			continue
		}
		box.Max.X = box.Min.X + c.Width*l.cellW
		col += c.Width
		fg, bg := resolve(c.Style.FG, palette.fg), c.Style.BG
		if c.Style.Reverse {
			fg, bg = resolve(c.Style.BG, palette.bg), fgOrDefault(c.Style.FG)
		}
		if bg != nil {
			draw.Draw(img, box, image.NewUniform(resolve(bg, palette.bg)), image.Point{}, draw.Src)
		}
		if c.Style.Dim {
			fg = mixRGB(fg, colorAt(palette.bg), dimMix)
		}
		face := fs[styleIndex(c.Style)]
		d := font.Drawer{Dst: img, Src: image.NewUniform(fg), Face: face, Dot: fixed.P(box.Min.X, box.Min.Y+l.ascent)}
		d.DrawString(standIns.Replace(c.Text))
		if c.Style.Underline {
			y := box.Min.Y + l.ascent + 2*scale
			draw.Draw(img, image.Rect(box.Min.X, y, box.Max.X, y+scale), image.NewUniform(fg), image.Point{}, draw.Src)
		}
	}
}

// standIns swaps marks test runners and prompts print, which JetBrains Mono lacks, for one-cell glyphs it has.
var standIns = strings.NewReplacer("✔", "✓", "✘", "✗", "✖", "✗", "⏺", "●", "―", "—",
	"ℹ", "i", "⎯", "─", "◼", "■", "◻", "□", "★", "*", "✱", "*", "✻", "*", "⎿", "└", "↳", "└", "⏵", "▶")

func fgOrDefault(c color.Color) color.Color {
	if c == nil {
		return colorAt(palette.fg)
	}
	return c
}

func styleIndex(s Style) int {
	i := 0
	if s.Bold {
		i |= 1
	}
	if s.Italic {
		i |= 2
	}
	return i
}

// resolve maps the 16 basic colors to the card's palette and keeps any other color as the command gave it.
func resolve(c color.Color, def uint32) color.NRGBA {
	switch v := c.(type) {
	case nil:
		return colorAt(def)
	case ansi.BasicColor:
		return colorAt(palette.ansi[v&15])
	case ansi.IndexedColor:
		if v < 16 {
			return colorAt(palette.ansi[v])
		}
	}
	return color.NRGBAModel.Convert(c).(color.NRGBA)
}

// fillRounded paints r with rounded corners of radius rad, anti-aliased over what is below.
func fillRounded(img *image.NRGBA, r image.Rectangle, rad int, c color.NRGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetNRGBA(x, y, over(img.NRGBAAt(x, y), c, roundCover(r, rad, x, y)))
		}
	}
}

// roundCover is how much of the pixel (x, y), of 256, lies in r with corners of radius rad.
func roundCover(r image.Rectangle, rad, x, y int) int {
	cx := min(max(x, r.Min.X+rad), r.Max.X-rad-1)
	cy := min(max(y, r.Min.Y+rad), r.Max.Y-rad-1)
	// Only the corners are round; a pixel on a straight edge is fully inside.
	if cx == x || cy == y {
		return 256
	}
	// Distance from the pixel's center to the corner circle's center, which sits at the far edge of
	// pixel (cx, cy).
	dx := float64(x-cx) + 0.5*sign(x-cx)
	dy := float64(y-cy) + 0.5*sign(y-cy)
	return int(math.Round(256 * min(max(float64(rad)+0.5-math.Hypot(dx, dy)+0.5, 0), 1)))
}

func sign(v int) float64 {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}

// over composites opaque src at cover/256 over dst.
func over(dst, src color.NRGBA, cover int) color.NRGBA {
	if cover >= 256 {
		return src
	}
	if cover <= 0 {
		return dst
	}
	if dst.A == 0 {
		return color.NRGBA{src.R, src.G, src.B, uint8(cover * 255 / 256)}
	}
	out := mixRGB(src, dst, cover)
	out.A = uint8(int(dst.A) + (255-int(dst.A))*cover/256)
	return out
}
