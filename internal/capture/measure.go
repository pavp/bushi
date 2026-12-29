package capture

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// minRuns is how few runs of a side say nothing: with fewer, its range is no range.
const minRuns = 3

// Runs are the values one side of a measurement gave, one per run.
type Runs struct {
	values []float64
	unit   string
	// decimals is the most any value was given with.
	decimals int
}

var (
	runLine = regexp.MustCompile(`^(\d+(?:\.(\d+))?)\s*(\p{L}[\p{L}/]{0,11}|%)$`)
	// rate is a unit of which more is better.
	rate = regexp.MustCompile(`(?i)/([mnuµμ]?s|sec|second|min|minute|h|hour|d|day)$|^([rtqf]p[smh]|i?ops|[kmg]?hz)$|bps$`)
)

// ParseRuns reads one value with its unit per line, as in "840 ms".
func ParseRuns(saved []byte) (Runs, error) {
	var r Runs
	if exit := SavedExit(saved); exit != nil && *exit != 0 {
		return r, fmt.Errorf("the command that printed it failed with exit %d", *exit)
	}
	for i, line := range strings.Split(ansi.Strip(string(saved)), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		m := runLine.FindStringSubmatch(line)
		if m == nil {
			return r, fmt.Errorf("line %d is not a value and its unit, such as 840 ms; save only one per run", i+1)
		}
		if r.unit != "" && m[3] != r.unit {
			return r, fmt.Errorf("line %d is in %s and the ones before in %s", i+1, m[3], r.unit)
		}
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return r, err
		}
		r.values, r.unit, r.decimals = append(r.values, v), m[3], max(r.decimals, len(m[2]))
	}
	if len(r.values) < minRuns {
		return r, fmt.Errorf("it has %d of the %d runs a side needs", len(r.values), minRuns)
	}
	slices.Sort(r.values)
	return r, nil
}

func (r Runs) median() float64 {
	n := len(r.values)
	return (r.values[(n-1)/2] + r.values[n/2]) / 2
}

// number writes v with no more decimals than were measured, fewer the larger it is.
func (r Runs) number(v float64) string {
	most := 3
	if v >= 100 {
		most = 0
	} else if v >= 10 {
		most = 1
	} else if v > 0 && v < 1 {
		most = 2 - int(math.Floor(math.Log10(v)))
	}
	places := min(r.decimals, most)
	unit := math.Pow10(places)
	return strconv.FormatFloat(math.Round(v*unit)/unit, 'f', places, 64)
}

func (r Runs) withUnit(number string) string {
	if r.unit == "%" {
		return number + "%"
	}
	return number + " " + r.unit
}

func (r Runs) spread() string {
	return r.withUnit(r.number(r.values[0]) + "–" + r.number(r.values[len(r.values)-1]))
}

// Measurement is one workload measured before and after a change.
type Measurement struct {
	name          string
	before, after Runs
}

// NewMeasurement compares the runs of a workload called name.
func NewMeasurement(name string, before, after Runs) (Measurement, error) {
	if before.unit != after.unit {
		return Measurement{}, fmt.Errorf("the before is in %s and the after in %s", before.unit, after.unit)
	}
	if after.median() == 0 && before.median() == 0 {
		return Measurement{}, errors.New("both sides measure 0")
	}
	return Measurement{hideInProse(name), before, after}, nil
}

// Describe names the workload and what it measured, for its alt text.
func (m Measurement) Describe() string {
	side := func(r Runs) string { return r.withUnit(r.number(r.median())) }
	return fmt.Sprintf("%s: median %s before in %d runs, %s after in %d runs", m.name, side(m.before), len(m.before.values), side(m.after), len(m.after.values))
}

// afterInk is green when the change made the measure better, red when worse and gray when it stayed.
func (m Measurement) afterInk() uint32 {
	before, after := m.before.median(), m.after.median()
	switch {
	case before == after:
		return palette.idle
	case (after < before) != rate.MatchString(m.before.unit):
		return palette.added
	}
	return palette.removed
}

// Measurement measures at 1x.
const (
	measureRow   = 32
	measureBar   = 16
	measureLabel = 64
	measureGap   = 12
	measureRange = 8
)

// Render draws both medians as bars from zero on one scale, over the range of each side.
func (m Measurement) Render() *image.NRGBA {
	const side, pad = sidePx * scale, padPx * scale
	l := newLayout(Card{})
	height := 2*pad + (2*measureRow+measureRange)*scale + l.lineH
	img, body := newWindow(windowWidth(), height, barLabel{icon: chartIcon, name: m.name, nameInk: palette.path, tag: "median", fill: palette.tag, tagInk: palette.tagText})
	fs := faces(fontSize * scale)
	text := func(x, y int, face font.Face, ink color.NRGBA, s string) {
		d := font.Drawer{Dst: img, Src: image.NewUniform(ink), Face: face, Dot: fixed.P(x, y+l.ascent)}
		d.DrawString(s)
	}
	sides := []struct {
		label string
		runs  Runs
		ink   uint32
	}{{"Before", m.before, palette.idle}, {"After", m.after, m.afterInk()}}
	most, room := math.Max(m.before.median(), m.after.median()), 0
	values := [2]string{}
	for i, s := range sides {
		values[i] = s.runs.withUnit(s.runs.number(s.runs.median()))
		room = max(room, font.MeasureString(fs[1], values[i]).Ceil())
	}
	left, right := body.Min.X+side+measureLabel*scale, body.Max.X-side-room-measureGap*scale
	for i, s := range sides {
		y := body.Min.Y + pad + i*measureRow*scale
		row := y + (measureRow*scale-l.lineH)/2
		text(body.Min.X+side, row, fs[0], colorAt(palette.fg), s.label)
		text(body.Max.X-side-font.MeasureString(fs[1], values[i]).Ceil(), row, fs[1], colorAt(palette.strong), values[i])
		// A bar too short for its round corners still shows.
		width := max(int(math.Round(float64(right-left)*s.runs.median()/most)), 2*scale)
		top := y + (measureRow-measureBar)*scale/2
		fillRounded(img, image.Rect(left, top, left+width, top+measureBar*scale), min(3*scale, width/2), colorAt(s.ink))
	}
	text(body.Min.X+side, body.Min.Y+pad+(2*measureRow+measureRange)*scale, fs[0], colorAt(palette.muted),
		fitText(fs[0], fmt.Sprintf("range: %s before, %s after", m.before.spread(), m.after.spread()), body.Dx()-2*side))
	return img
}
