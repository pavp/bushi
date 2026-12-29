package capture

import (
	"fmt"
	"image"
	"image/draw"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

var envAssignment = regexp.MustCompile(`^[A-Za-z_]\w*=`)

// barName is the program a command runs, past the variables set for it, or a plain word when no command is known.
func barName(c Card) string {
	for _, f := range strings.Fields(c.Command) {
		if !envAssignment.MatchString(f) {
			return filepath.Base(f)
		}
	}
	return "output"
}

// closes reports whether the card ends in a new prompt, as a terminal does once a command is done.
func (c Card) closes() bool { return c.Title == "" }

// bar is the window's top strip, inside the frame.
func (l layout) bar() image.Rectangle {
	in := l.card.Inset(l.border)
	in.Max.Y = l.card.Min.Y + barPx*scale
	return in
}

func drawBar(img *image.NRGBA, l layout, c Card) {
	bar, faces := l.bar(), faces(barFont)
	fillRounded(img, bar, l.radius-l.border, colorAt(palette.bar))
	draw.Draw(img, image.Rect(bar.Min.X, bar.Max.Y-l.radius, bar.Max.X, bar.Max.Y), image.NewUniform(colorAt(palette.bar)), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(bar.Min.X, bar.Max.Y, bar.Max.X, bar.Max.Y+l.border), image.NewUniform(colorAt(palette.border)), image.Point{}, draw.Src)

	m := faces[0].Metrics()
	baseline := bar.Min.Y + (bar.Dy()-(m.Ascent+m.Descent).Round())/2 + m.Ascent.Round()
	text := func(x int, face font.Face, rgb uint32, s string) {
		d := font.Drawer{Dst: img, Src: image.NewUniform(colorAt(rgb)), Face: face, Dot: fixed.P(x, baseline)}
		d.DrawString(s)
	}
	left := l.card.Min.X + l.pad
	text(left, faces[1], palette.muted, ">_")
	text(left+font.MeasureString(faces[1], ">_ ").Round(), faces[0], palette.muted, barName(c))
	if c.Exit == nil {
		return
	}
	fill, ink := palette.okTag, palette.okText
	if *c.Exit != 0 {
		fill, ink = palette.badTag, palette.badText
	}
	tag := fmt.Sprintf("exit %d", *c.Exit)
	width := font.MeasureString(faces[0], tag).Round()
	right := l.card.Max.X - l.pad
	fillRounded(img, image.Rect(right-width-14*scale, bar.Min.Y+7*scale, right, bar.Max.Y-6*scale), 5*scale, colorAt(fill))
	text(right-width-7*scale, faces[0], ink, tag)
}
