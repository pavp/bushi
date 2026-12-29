package capture

import (
	"image"
	"strings"
	"testing"
)

func runs(t *testing.T, saved string) Runs {
	t.Helper()
	r, err := ParseRuns([]byte(saved))
	if err != nil {
		t.Fatalf("%q: %v", saved, err)
	}
	return r
}

func measured(t *testing.T, before, after string) Measurement {
	t.Helper()
	m, err := NewMeasurement("report", runs(t, before), runs(t, after))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMeasurementGivesMedianAndRange(t *testing.T) {
	for _, tc := range []struct{ in, median, spread string }{
		{"901 ms\n812 ms\n840 ms\n", "840", "812–901 ms"},
		{"1.25s\n\n1.5s\n2s\n1.75s", "1.63", "1.25–2.00 s"},
		{"416 ms\n417 ms\n400 ms\n450 ms", "417", "400–450 ms"},
		{"0.0004 s\n0.0005 s\n0.0003 s", "0.0004", "0.0003–0.0005 s"},
		{"10%\n12%\n11%", "11", "10–12%"},
		{"1234.56 req/s\n1200 req/s\n1300 req/s", "1235", "1200–1300 req/s"},
	} {
		r := runs(t, tc.in)
		if got := r.number(r.median()); got != tc.median || r.spread() != tc.spread {
			t.Errorf("%q has median %s and range %s, want %s and %s", tc.in, got, r.spread(), tc.median, tc.spread)
		}
	}
	if got := measured(t, "4 ms\n5 ms\n6 ms", "1 ms\n2 ms\n3 ms\n4 ms").Describe(); got != "report: median 5 ms before in 3 runs, 3 ms after in 4 runs" {
		t.Errorf("reads %q", got)
	}
}

func TestMeasurementHidesASecretInItsName(t *testing.T) {
	r := runs(t, "1 ms\n1 ms\n1 ms")
	m, err := NewMeasurement("login --password hunter2, token is hunter3", r, r)
	if err != nil || strings.Contains(m.name+m.Describe(), "hunter") {
		t.Errorf("reads %q, %v", m.Describe(), err)
	}
}

func TestMeasurementKnowsWhereMoreIsBetter(t *testing.T) {
	for unit, more := range map[string]bool{"ops/ms": true, "ops/us": true, "ops/ns": true, "MB/s": true, "req/min": true, "rpm": true, "tpm": true, "Mbps": true, "iops": true, "ms": false, "ms/op": false, "MB": false, "s": false} {
		few, many := strings.Repeat("11 "+unit+"\n", 3), strings.Repeat("41 "+unit+"\n", 3)
		if ink := measured(t, few, many).afterInk(); (ink == palette.added) != more {
			t.Errorf("%s: more counts as better %v, want %v", unit, !more, more)
		}
	}
}

func TestMeasurementRefusals(t *testing.T) {
	for in, why := range map[string]string{
		"840 ms\n850 ms":       "2 of the 3 runs",
		"":                     "0 of the 3 runs",
		"840\n850\n860":        "line 1",
		"1,200 ms\n1 ms\n2 ms": "line 1",
		"real 1.2 s\n1 s\n1 s": "line 1",
		"840 ms\n0.8 s\n1 s":   "line 2 is in s",
		string(WithExit([]byte("1 ms\n1 ms\n1 ms\n"), 3)): "exit 3",
	} {
		if _, err := ParseRuns([]byte(in)); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%q gives %v, want it to say %q", in, err, why)
		}
	}
	if _, err := NewMeasurement("x", runs(t, "1 s\n1 s\n1 s"), runs(t, "1 ms\n1 ms\n1 ms")); err == nil {
		t.Error("two units are compared")
	}
	if _, err := NewMeasurement("x", runs(t, "0 s\n0 s\n0 s"), runs(t, "0 s\n0 s\n0 s")); err == nil {
		t.Error("nothing measured is drawn")
	}
}

func TestMeasurementBarsShareAScaleAndTellBetterFromWorse(t *testing.T) {
	const slow, fast = "800 ms\n800 ms\n800 ms", "200 ms\n200 ms\n200 ms"
	const few, many = "10 req/s\n10 req/s\n10 req/s", "40 req/s\n40 req/s\n40 req/s"
	width := func(img *image.NRGBA, ink uint32) int {
		at := find(t, img, colorAt(ink), img.Rect)
		return countIn(img, image.Rect(0, at.Y+measureBar, img.Rect.Max.X, at.Y+measureBar+1), colorAt(ink))
	}
	for _, tc := range []struct {
		name, before, after string
		ink                 uint32
		ratio               float64
	}{
		{"faster", slow, fast, palette.added, 0.25}, {"slower", fast, slow, palette.removed, 4},
		{"more requests", few, many, palette.added, 4}, {"fewer requests", many, few, palette.removed, 0.25},
	} {
		img := measured(t, tc.before, tc.after).Render()
		got := float64(width(img, tc.ink)) / float64(width(img, palette.idle))
		if got < tc.ratio*0.98 || got > tc.ratio*1.02 {
			t.Errorf("%s: the after bar is %.2f times the before, want %.2f", tc.name, got, tc.ratio)
		}
	}
	same := measured(t, slow, slow).Render()
	if countIn(same, same.Rect, colorAt(palette.added))+countIn(same, same.Rect, colorAt(palette.removed)) != 0 {
		t.Error("no change is drawn as one")
	}
	if none := measured(t, slow, "0 ms\n0 ms\n0 ms").Render(); countIn(none, none.Rect, colorAt(palette.added)) == 0 {
		t.Error("a zero shows no bar")
	}
}
