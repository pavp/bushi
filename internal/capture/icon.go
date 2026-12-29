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
