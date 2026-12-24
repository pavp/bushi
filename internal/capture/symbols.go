package capture

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// strokes says where Go Mono draws its light lines in a cell, in pixels from the cell's left edge and the baseline.
type strokes struct {
	across, down fixed.Rectangle26_6
}

func strokesOf(face font.Face) strokes {
	across, _, _ := face.GlyphBounds('─')
	down, _, _ := face.GlyphBounds('│')
	return strokes{across, down}
}

func px(v fixed.Int26_6) float64 { return float64(v) / 64 }

// shape reports whether a point of the cell, from its left edge and the baseline, is inked.
type shape func(x, y float64) bool

// symbol is the shape of a rune Go Mono lacks, sized to meet the lines around it; ok is false for any other.
func symbol(r rune, face font.Face, cellW int) (s shape, ok bool) {
	st, w := strokesOf(face), float64(cellW)
	top, bottom := px(st.across.Min.Y), px(st.across.Max.Y)
	left, right := px(st.down.Min.X), px(st.down.Max.X)
	cx, cy := (left+right)/2, (top+bottom)/2
	switch r {
	case '╭':
		return corner(w, left, right, top, px(st.down.Max.Y), 1, 1, cx, cy), true
	case '╮':
		return corner(0, left, right, top, px(st.down.Max.Y), -1, 1, cx, cy), true
	case '╰':
		return corner(w, left, right, top, px(st.down.Min.Y), 1, -1, cx, cy), true
	case '╯':
		return corner(0, left, right, top, px(st.down.Min.Y), -1, -1, cx, cy), true
	case '▸':
		return triangle(cx, cy, 1, 0, w*0.7), true
	case '▶':
		return triangle(cx, cy, 1, 0, w*0.9), true
	case '◂':
		return triangle(cx, cy, -1, 0, w*0.7), true
	case '◀':
		return triangle(cx, cy, -1, 0, w*0.9), true
	case '▾':
		return triangle(cx, cy, 0, 1, w*0.7), true
	case '▴':
		return triangle(cx, cy, 0, -1, w*0.7), true
	}
	return nil, false
}

// corner is a quarter turn from the horizontal line, which reaches the cell's side at endX, to the vertical one,
// which reaches endY; dx and dy point from the corner to those ends.
func corner(endX, left, right, top, endY, dx, dy, cx, cy float64) shape {
	halfV, halfH := (right-left)/2, cy-top
	radius := math.Abs(endX-cx) * 0.9
	ox, oy := cx+dx*radius, cy+dy*radius
	return func(x, y float64) bool {
		alongX, alongY := (x-ox)*dx, (y-oy)*dy
		switch {
		case alongX >= 0:
			return math.Abs(y-cy) < halfH && (endX-x)*dx >= 0
		case alongY >= 0:
			return math.Abs(x-cx) < halfV && (endY-y)*dy >= 0
		}
		d := math.Hypot(x-ox, y-oy)
		return math.Abs(d-radius) < math.Max(halfV, halfH)
	}
}

// triangle points to (dx, dy) and is size long and wide, centered on cx, cy.
func triangle(cx, cy, dx, dy, size float64) shape {
	return func(x, y float64) bool {
		along := (x-cx)*dx + (y-cy)*dy + size/2
		across := math.Abs((x-cx)*dy + (y-cy)*dx)
		return along >= 0 && across <= (size-along)/2
	}
}

// samples is the grid of points per pixel side that smooths a shape's edges.
const samples = 8

// draw inks s in box, whose text sits on baseline.
func (s shape) draw(img *image.NRGBA, box image.Rectangle, baseline int, fg color.NRGBA) {
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			n := 0
			for j := range samples {
				for i := range samples {
					if s(float64(x-box.Min.X)+(float64(i)+0.5)/samples, float64(y-baseline)+(float64(j)+0.5)/samples) {
						n++
					}
				}
			}
			img.SetNRGBA(x, y, over(img.NRGBAAt(x, y), fg, n*256/(samples*samples)))
		}
	}
}
