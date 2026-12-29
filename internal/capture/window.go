package capture

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

var envAssignments = regexp.MustCompile(`^(\s*[A-Za-z_]\w*=("[^"]*"|'[^']*'|\S)*\s+)+`)

// maxName keeps a program's name clear of the exit tag on the narrower card.
const maxName = 30

// windowWidth is the inside of a window shown alone in a pull request, in pixels.
func windowWidth() int { return (soloPx - 2*(marginPx+borderPx)) * scale }

// newWindow draws an empty window under a bar that says b, with a body of width by height pixels, and returns where the body is.
func newWindow(width, height int, b barLabel) (*image.NRGBA, image.Rectangle) {
	margin, line := marginPx*scale, borderPx*scale
	bar := image.Rect(margin+line, margin+line, margin+line+width, margin+barPx*scale)
	body := image.Rect(bar.Min.X, bar.Max.Y+line, bar.Max.X, bar.Max.Y+line+height)
	inner := bar.Union(body)
	img := image.NewNRGBA(image.Rectangle{Max: inner.Max.Add(image.Pt(margin+line, margin+line))})
	fillRounded(img, inner.Inset(-line), radiusPx*scale, colorAt(palette.border))
	fillRounded(img, inner, radiusPx*scale-line, colorAt(palette.bg))
	drawBar(img, bar, bar.Min.X+padPx*scale, bar.Max.X-padPx*scale, radiusPx*scale-line, scale, b)
	return img, body
}

// markRow marks row, a strip of a window's body, as removed or added, inside the window's rounded corners.
func markRow(img *image.NRGBA, body, row image.Rectangle, b Band, tint bool) {
	edge, fill := palette.removed, palette.removedTint
	if b == Added {
		edge, fill = palette.added, palette.addedTint
	}
	window := body
	window.Min.Y -= barPx * scale
	paint := func(r image.Rectangle, c color.NRGBA) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				img.SetNRGBA(x, y, over(img.NRGBAAt(x, y), c, roundCover(window, (radiusPx-borderPx)*scale, x, y)))
			}
		}
	}
	if tint {
		paint(row, colorAt(fill))
	}
	row.Max.X = row.Min.X + accentPx*scale
	paint(row, colorAt(edge))
}

// drawTextAt draws line in l's cells with its top left corner at the point at.
func drawTextAt(img *image.NRGBA, l layout, fs [4]font.Face, at image.Point, line Line) {
	l.pad, l.card = 0, image.Rectangle{Min: at.Sub(image.Pt(0, barPx*scale))}
	drawLine(img, l, fs, 0, line)
}

// barName is the program a command runs, past the variables set for it, or a plain word when no command is known.
func barName(c Card) string {
	program := strings.Fields(envAssignments.ReplaceAllString(c.Command, ""))
	if len(program) == 0 {
		return "output"
	}
	name := []rune(filepath.Base(program[0]))
	if len(name) > maxName {
		return string(name[:maxName-1]) + "…"
	}
	return string(name)
}

// closes reports whether the card ends in a new prompt, as a terminal does once a command is done.
func (c Card) closes() bool { return c.Title == "" && c.Request == nil }

// bar is the window's top strip, inside the frame.
func (l layout) bar() image.Rectangle {
	in := l.card.Inset(l.border)
	in.Max.Y = l.card.Min.Y + barPx*scale
	return in
}

// barLabel is what a window's bar says: an icon, a name and a tag at its right.
type barLabel struct {
	// icon is drawn before the text; the terminal's one is text itself.
	icon icon
	// lead is the bold start of the name.
	lead                           string
	name                           string
	tag                            string
	leadInk, nameInk, fill, tagInk uint32
}

// label is what the bar of c says.
func (c Card) label() barLabel {
	if c.Request != nil {
		return c.Request.label()
	}
	b := barLabel{lead: ">_", name: barName(c), leadInk: palette.muted, nameInk: palette.muted, fill: palette.okTag, tagInk: palette.okText}
	if c.Exit != nil {
		b.tag = fmt.Sprintf("exit %d", *c.Exit)
		if *c.Exit != 0 {
			b.fill, b.tagInk = palette.badTag, palette.badText
		}
	}
	return b
}

// Bar measures at 1x.
const (
	iconPx  = 14
	iconGap = 9
	tagPad  = 7
)

// width is the room b takes at unit pixels per 1x pixel, its name whole.
func (b barLabel) width(unit float64) int {
	fs := faces(barFont * unit)
	w := font.MeasureString(fs[1], b.lead+" ").Round() + font.MeasureString(fs[0], b.name).Round()
	if b.icon != nil {
		w += int((iconPx + iconGap) * unit)
	}
	if b.tag != "" {
		w += font.MeasureString(fs[0], b.tag).Round() + int((2*tagPad+iconGap)*unit)
	}
	return w
}

// drawBar draws b between left and right on bar, a strip with rounded top corners; a name too long for it is cut.
func drawBar(img *image.NRGBA, bar image.Rectangle, left, right, radius int, unit float64, b barLabel) {
	px := func(v float64) int { return int(math.Round(v * unit)) }
	fs, line := faces(barFont*unit), px(borderPx)
	fillRounded(img, bar, radius, colorAt(palette.bar))
	draw.Draw(img, image.Rect(bar.Min.X, bar.Max.Y-radius, bar.Max.X, bar.Max.Y), image.NewUniform(colorAt(palette.bar)), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(bar.Min.X, bar.Max.Y, bar.Max.X, bar.Max.Y+line), image.NewUniform(colorAt(palette.border)), image.Point{}, draw.Src)

	m := fs[0].Metrics()
	baseline := bar.Min.Y + (bar.Dy()-(m.Ascent+m.Descent).Round())/2 + m.Ascent.Round()
	text := func(x int, face font.Face, rgb uint32, s string) {
		d := font.Drawer{Dst: img, Src: image.NewUniform(colorAt(rgb)), Face: face, Dot: fixed.P(x, baseline)}
		d.DrawString(s)
	}
	end := right
	if b.tag != "" {
		width := font.MeasureString(fs[0], b.tag).Round()
		fillRounded(img, image.Rect(right-width-px(2*tagPad), bar.Min.Y+px(7), right, bar.Max.Y-px(6)), px(5), colorAt(b.fill))
		text(right-width-px(tagPad), fs[0], b.tagInk, b.tag)
		end = right - width - px(2*tagPad+iconGap)
	}
	if b.icon != nil {
		b.icon.draw(img, image.Pt(left, bar.Min.Y+(bar.Dy()-px(iconPx))/2), px(iconPx), colorAt(palette.icon))
		left += px(iconPx + iconGap)
	}
	if b.lead != "" {
		text(left, fs[1], b.leadInk, b.lead)
		left += font.MeasureString(fs[1], b.lead+" ").Round()
	}
	name := fitText(fs[0], b.name, end-left)
	for i, part := range strings.Split(name, redacted) {
		if i > 0 {
			drawVeil(img, image.Pt(left, baseline), fs[1], len(filler), unit, colorAt(palette.veil))
			left += font.MeasureString(fs[0], redacted).Round()
		}
		text(left, fs[0], b.nameInk, part)
		left += font.MeasureString(fs[0], part).Round()
	}
}

// fitText cuts s with an ellipsis when it is wider than room.
func fitText(face font.Face, s string, room int) string {
	if font.MeasureString(face, s).Round() <= room {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && font.MeasureString(face, string(r)+"…").Round() > room {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}
