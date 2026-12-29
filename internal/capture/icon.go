package capture

import (
	"image"
	"image/color"
	"math"
)

// icon is a line drawing on a 16 by 16 grid, each stroke a run of joined points.
type icon [][]iconPoint

type iconPoint struct{ x, y float64 }

const iconStroke = 1.5

// arrowsIcon is a request going out and its response coming back.
var arrowsIcon = icon{
	{{2, 5.5}, {13, 5.5}}, {{10, 2.5}, {13, 5.5}, {10, 8.5}},
	{{14, 10.5}, {3, 10.5}}, {{6, 7.5}, {3, 10.5}, {6, 13.5}},
}

// speechIcon is a speech bubble.
var speechIcon = icon{{{2.5, 3.5}, {13.5, 3.5}, {13.5, 11}, {7, 11}, {4, 13.5}, {4, 11}, {2.5, 11}, {2.5, 3.5}}}

// codeIcon is a pair of angle brackets.
var codeIcon = icon{{{5.5, 4}, {2, 8}, {5.5, 12}}, {{10.5, 4}, {14, 8}, {10.5, 12}}}

// chartIcon is three bars of a chart.
var chartIcon = icon{{{3, 13}, {3, 8}}, {{8, 13}, {8, 3}}, {{13, 13}, {13, 6}}}

// gridIcon is a table with its header and first column.
var gridIcon = icon{{{2.5, 3}, {13.5, 3}, {13.5, 13}, {2.5, 13}, {2.5, 3}}, {{2.5, 6.5}, {13.5, 6.5}}, {{6.5, 6.5}, {6.5, 13}}}

// globeIcon is a globe with its equator and one meridian on each side.
var globeIcon = icon{
	curve(iconPoint{8, 2.5}, iconPoint{15.33, 2.5}, iconPoint{15.33, 13.5}, iconPoint{8, 13.5}),
	curve(iconPoint{8, 2.5}, iconPoint{0.67, 2.5}, iconPoint{0.67, 13.5}, iconPoint{8, 13.5}),
	{{2.5, 8}, {13.5, 8}},
	curve(iconPoint{8, 2.5}, iconPoint{11, 6}, iconPoint{11, 10}, iconPoint{8, 13.5}),
	curve(iconPoint{8, 2.5}, iconPoint{5, 6}, iconPoint{5, 10}, iconPoint{8, 13.5}),
}

// curve is a cubic Bézier curve as joined points.
func curve(a, b, c, d iconPoint) []iconPoint {
	const steps = 16
	out := make([]iconPoint, steps+1)
	for i := range out {
		t := float64(i) / steps
		u := 1 - t
		at := func(a, b, c, d float64) float64 { return u*u*u*a + 3*u*u*t*b + 3*u*t*t*c + t*t*t*d }
		out[i] = iconPoint{at(a.x, b.x, c.x, d.x), at(a.y, b.y, c.y, d.y)}
	}
	return out
}

// draw strokes the icon in a square of size pixels at the point at, anti-aliased.
func (ic icon) draw(img *image.NRGBA, at image.Point, size int, c color.NRGBA) {
	unit := float64(size) / 16
	for y := range size {
		for x := range size {
			px, py := (float64(x)+0.5)/unit, (float64(y)+0.5)/unit
			near := math.Inf(1)
			for _, stroke := range ic {
				for i := 1; i < len(stroke); i++ {
					near = min(near, distance(px, py, stroke[i-1], stroke[i]))
				}
			}
			cover := min(max((iconStroke/2-near)*unit+0.5, 0), 1)
			p := at.Add(image.Pt(x, y))
			img.SetNRGBA(p.X, p.Y, over(img.NRGBAAt(p.X, p.Y), c, int(math.Round(256*cover))))
		}
	}
}

// distance is how far the point is from the segment a to b.
func distance(x, y float64, a, b iconPoint) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	along := min(max(((x-a.x)*dx+(y-a.y)*dy)/(dx*dx+dy*dy), 0), 1)
	return math.Hypot(x-a.x-along*dx, y-a.y-along*dy)
}
