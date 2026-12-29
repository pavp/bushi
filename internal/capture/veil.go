package capture

import (
	"image"
	"image/color"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// filler is what every veil blurs. Blurring the secret itself could be undone; nothing of it reaches the image.
const filler = "nomeaonsue"

// veilRadius is how far a veil's blur reaches, at 1x.
const veilRadius = 2.4

// veiled marks the cells of l that spell a hidden secret, before a line break can part them.
func veiled(l Line) Line {
	text := l.Text()
	if !strings.Contains(text, redacted) {
		return l
	}
	l = append(Line{}, l...)
	at := 0
	for i := range l {
		if strings.HasPrefix(text[at:], redacted) {
			for j := range utf8.RuneCountInString(redacted) {
				l[i+j].Veiled = true
			}
		}
		at += len(l[i].Text)
	}
	return l
}

// drawVeil draws cells columns of blurred filler from the baseline point at.
func drawVeil(img *image.NRGBA, at image.Point, face font.Face, cells int, unit float64, ink color.NRGBA) {
	m := face.Metrics()
	text := filler[:cells]
	reach := max(int(veilRadius*unit+0.5), 1)
	pad := 3 * reach
	area := image.Rect(at.X-pad, at.Y-m.Ascent.Ceil()-pad, at.X+font.MeasureString(face, text).Ceil()+pad, at.Y+m.Descent.Ceil()+pad)
	mask := image.NewAlpha(area)
	d := font.Drawer{Dst: mask, Src: image.Opaque, Face: face, Dot: fixed.P(at.X, at.Y)}
	d.DrawString(text)
	for range 3 {
		blur(mask.Pix, area.Dx(), area.Dy(), 1, mask.Stride, reach)
		blur(mask.Pix, area.Dy(), area.Dx(), mask.Stride, 1, reach)
	}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if a := int(mask.AlphaAt(x, y).A); a > 0 && (image.Point{x, y}).In(img.Rect) {
				img.SetNRGBA(x, y, over(img.NRGBAAt(x, y), ink, min(a*veilGain/100, 255)))
			}
		}
	}
}

// veilGain, in percent, gives back the weight that blurring takes from thin letters.
const veilGain = 190

// blur averages each of lines runs of n values, step apart, over reach values at each side.
func blur(pix []uint8, n, lines, step, next, reach int) {
	run := make([]int, n)
	for line := range lines {
		for i := range run {
			run[i] = int(pix[line*next+i*step])
		}
		sum := 0
		for i := range min(reach, n) {
			sum += run[i]
		}
		for i := range run {
			if i+reach < n {
				sum += run[i+reach]
			}
			if i-reach-1 >= 0 {
				sum -= run[i-reach-1]
			}
			pix[line*next+i*step] = uint8(sum / (2*reach + 1))
		}
	}
}
