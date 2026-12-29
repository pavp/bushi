package capture

import (
	"fmt"
	"image"
	"image/draw"
	"math"
)

// Shot is a web screenshot to frame as the browser it was taken in.
type Shot struct {
	Image image.Image
	// Path is the page's address without its host, or a word such as Reference for what no page showed.
	Path string
	// Size is the viewport it was taken at, the image's own size when zero.
	Size image.Point
	// Published is the width a pull request shows the framed image at; the bar's text reads the same at any.
	Published int
}

func (s Shot) label() barLabel {
	return barLabel{icon: globeIcon, name: cleanPath(s.Path), nameInk: palette.path,
		tag: fmt.Sprintf("%d × %d", s.Size.X, s.Size.Y), fill: palette.tag, tagInk: palette.tagText}
}

// Frame draws s under a browser's bar on a transparent canvas, its pixels as they are.
func Frame(s Shot) *image.NRGBA {
	shot := image.NewNRGBA(image.Rectangle{Max: s.Image.Bounds().Size()})
	draw.Draw(shot, shot.Rect, image.White, image.Point{}, draw.Src)
	draw.Draw(shot, shot.Rect, s.Image, s.Image.Bounds().Min, draw.Over)
	if s.Size == (image.Point{}) {
		s.Size = shot.Rect.Size()
	}
	place := s.Published - 2*(marginPx+borderPx)
	// unit is how many of its pixels make one on the page, which never shows it larger than it was.
	unit := float64(shot.Rect.Dx()) / float64(min(s.Size.X, place))
	if unit < 1.5 {
		// Drawn at this density the bar's text would blur; each pixel becomes four equal ones.
		shot, unit = doubled(shot), 2*unit
	}
	px := func(v float64) int { return max(int(math.Round(v*unit)), 1) }
	margin, border, radius := px(marginPx), px(borderPx), px(radiusPx)

	width := max(shot.Rect.Dx(), px(float64(place)))
	bar := image.Rect(margin+border, margin+border, margin+border+width, margin+px(barPx))
	page := image.Rect(bar.Min.X, bar.Max.Y+border, bar.Max.X, bar.Max.Y+border+shot.Rect.Dy())
	inner := bar.Union(page)
	img := image.NewNRGBA(image.Rectangle{Max: inner.Max.Add(image.Pt(margin+border, margin+border))})
	fillRounded(img, inner.Inset(-border), radius, colorAt(palette.border))
	fillRounded(img, inner, radius-border, colorAt(palette.bg))

	at := image.Pt(page.Min.X+(page.Dx()-shot.Rect.Dx())/2, page.Min.Y)
	for y := range shot.Rect.Dy() {
		for x := range shot.Rect.Dx() {
			p := at.Add(image.Pt(x, y))
			img.SetNRGBA(p.X, p.Y, over(img.NRGBAAt(p.X, p.Y), shot.NRGBAAt(x, y), roundCover(inner, radius-border, p.X, p.Y)))
		}
	}
	drawBar(img, bar, bar.Min.X+px(padPx), bar.Max.X-px(padPx), radius-border, unit, s.label())
	return img
}

func doubled(src *image.NRGBA) *image.NRGBA {
	out := image.NewNRGBA(image.Rectangle{Max: src.Rect.Size().Mul(2)})
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			out.SetNRGBA(x, y, src.NRGBAAt(x/2, y/2))
		}
	}
	return out
}
