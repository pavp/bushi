package capture

import (
	"image"
	"image/color"
	"math"
	"testing"
)

// page is a screenshot whose every pixel tells its place.
func page(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), uint8(x/256 + y/256*16), 0xff})
		}
	}
	return img
}

// find returns where the pixel of shot at (x, y) starts in img.
func find(t *testing.T, img *image.NRGBA, want color.NRGBA, near image.Rectangle) image.Point {
	t.Helper()
	for y := near.Min.Y; y < near.Max.Y; y++ {
		for x := near.Min.X; x < near.Max.X; x++ {
			if img.NRGBAAt(x, y) == want {
				return image.Pt(x, y)
			}
		}
	}
	t.Fatalf("no pixel %v in %v", want, near)
	return image.Point{}
}

func TestFrameKeepsTheScreenshotsPixels(t *testing.T) {
	for _, tc := range []struct {
		name            string
		w, h, published int
		times           int
	}{{"desktop", 1440, 300, 760, 1}, {"desktop in a pair", 1440, 300, 400, 1}, {"phone", 375, 300, 400, 2}, {"phone alone", 375, 300, 760, 2}} {
		shot := page(tc.w, tc.h)
		img := Frame(Shot{Image: shot, Path: "/teams", Published: tc.published})
		at := find(t, img, shot.NRGBAAt(100, 100), img.Rect).Sub(image.Pt(100*tc.times, 100*tc.times))
		// The bottom corners are the frame's, rounded; every other pixel is the screenshot's.
		round := int(float64(radiusPx*img.Rect.Dx())/float64(tc.published)) + 1
		wrong := 0
		for y := range tc.h * tc.times {
			for x := range tc.w * tc.times {
				corner := y >= tc.h*tc.times-round && (x < round || x >= tc.w*tc.times-round)
				if !corner && img.NRGBAAt(at.X+x, at.Y+y) != shot.NRGBAAt(x/tc.times, y/tc.times) {
					wrong++
				}
			}
		}
		if wrong != 0 {
			t.Errorf("%s: %d pixels differ from the screenshot", tc.name, wrong)
		}
		if left, right := at.X, img.Rect.Dx()-at.X-tc.w*tc.times; left-right > 1 || right-left > 1 {
			t.Errorf("%s: %d pixels at its left and %d at its right, want it centered", tc.name, left, right)
		}
	}
}

func TestFrameBarReadsTheSameAtAnyPublishedWidth(t *testing.T) {
	for _, tc := range []struct{ w, published int }{{1440, 760}, {1440, 400}, {1440, 260}, {375, 760}, {375, 400}, {2880, 760}} {
		img := Frame(Shot{Image: page(tc.w, 200), Path: "/teams", Published: tc.published})
		unit := float64(img.Rect.Dx()) / float64(tc.published)
		x, bar := img.Rect.Dx()/2, 0
		for y := range img.Rect.Dy() {
			if img.NRGBAAt(x, y) == colorAt(palette.bar) {
				bar++
			}
		}
		if got := float64(bar) / unit; math.Abs(got-(barPx-borderPx)) > 1 {
			t.Errorf("%d px published at %d: the bar shows %.1f px tall, want %d", tc.w, tc.published, got, barPx-borderPx)
		}
		if unit < 1.5 {
			t.Errorf("%d px published at %d: %.2f pixels for each one shown, too few to read", tc.w, tc.published, unit)
		}
	}
}

func TestFrameNamesThePageAndItsSize(t *testing.T) {
	for _, tc := range []struct {
		shot      Shot
		name, tag string
	}{
		{Shot{Path: "/settings/team", Size: image.Pt(1440, 900)}, "/settings/team", "1440 × 900"},
		{Shot{Path: "http://localhost:3000/a?token=abc&b=1#top", Size: image.Pt(375, 812)}, "/a?token=" + redacted + "&b=1#top", "375 × 812"},
		{Shot{Path: "Reference", Size: image.Pt(10, 20)}, "Reference", "10 × 20"},
	} {
		if got := tc.shot.label(); got.name != tc.name || got.tag != tc.tag || got.icon == nil {
			t.Errorf("%+v: bar says %q and %q, want %q and %q", tc.shot, got.name, got.tag, tc.name, tc.tag)
		}
	}
	plain, given := Frame(Shot{Image: page(300, 40), Path: "/", Published: 400}), Frame(Shot{Image: page(300, 40), Path: "/", Size: image.Pt(300, 40), Published: 400})
	if string(plain.Pix) != string(given.Pix) {
		t.Errorf("a shot with no size does not say its image's")
	}
}

func TestFrameHasRoundedCornersOnATransparentCanvas(t *testing.T) {
	img := Frame(Shot{Image: page(1440, 300), Path: "/", Published: 760})
	unit := float64(img.Rect.Dx()) / 760
	m := int(marginPx*unit) + 1
	b := img.Rect.Max
	for _, p := range []image.Point{{0, 0}, {m, m}, {b.X - m - 1, m}, {m, b.Y - m - 1}, {b.X - m - 1, b.Y - m - 1}} {
		if got := img.NRGBAAt(p.X, p.Y); got.A != 0 {
			t.Errorf("corner %v is %v, want it transparent", p, got)
		}
	}
}
