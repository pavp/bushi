package capture

import (
	"maps"
	"strings"
	"testing"
)

func TestDiffCardsIdenticalOutputs(t *testing.T) {
	p := DiffCards(Card{Command: "bushi task status"}, []byte("a\nb"), []byte("a\nb"))
	if len(p.Before.Bands) != 0 || len(p.After.Bands) != 0 {
		t.Errorf("bands = %v and %v, want none for identical outputs", p.Before.Bands, p.After.Bands)
	}
	if !p.SideBySide {
		t.Errorf("narrow outputs stack, want side by side")
	}
	if p.Before.Command != "bushi task status" || p.After.Command != "bushi task status" {
		t.Errorf("commands = %q and %q", p.Before.Command, p.After.Command)
	}
}

func TestDiffCardsMarksRemovedAndAddedLines(t *testing.T) {
	p := DiffCards(Card{Command: "x"}, []byte("a\nb\nc"), []byte("a\nB\nc\n\x1b[31merror: d\x1b[0m"))
	if want := map[int]Band{1: Removed}; !maps.Equal(p.Before.Bands, want) {
		t.Errorf("before bands = %v, want %v", p.Before.Bands, want)
	}
	// An added error line keeps its own red text; its mark says it was added.
	if want := map[int]Band{1: Added, 3: Added}; !maps.Equal(p.After.Bands, want) {
		t.Errorf("after bands = %v, want %v", p.After.Bands, want)
	}
}

func TestMarksTintTheRowUnlessEveryLineChanged(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		tinted              bool
	}{
		{"one line of two", "same\nold", "same\nnew", true},
		{"every line, blank ones aside", "old\n\nold too", "new\n\nnew too", false},
	} {
		p := DiffCards(Card{Command: "x"}, []byte(tc.before), []byte(tc.after))
		for _, side := range []struct {
			card       Card
			edge, tint uint32
		}{{p.Before, palette.removed, palette.removedTint}, {p.After, palette.added, palette.addedTint}} {
			img, l := render(t, side.card)
			last := len(side.card.Grid.Lines)
			r := l.row(last)
			mid := (r.Min.Y + r.Max.Y) / 2
			if got := img.NRGBAAt(l.card.Min.X+l.border+1, mid); got != colorAt(side.edge) {
				t.Errorf("%s: edge = %v, want %06x", tc.name, got, side.edge)
			}
			want := side.tint
			if !tc.tinted {
				want = palette.bg
			}
			if got := img.NRGBAAt(l.card.Max.X-l.pad, mid); got != colorAt(want) {
				t.Errorf("%s: row = %v, want %06x", tc.name, got, want)
			}
		}
	}
}

func TestDiffCardsEqualSize(t *testing.T) {
	p := DiffCards(Card{Command: "x"}, []byte("short"), []byte("a much longer line\nand a second\nand a third"))
	b, a := Render(p.Before).Bounds(), Render(p.After).Bounds()
	if b != a {
		t.Errorf("before is %v, after is %v, want the same size", b.Size(), a.Size())
	}
	if len(p.Before.Grid.Lines) != 1 {
		t.Errorf("before has %d lines, want the 1 the command printed", len(p.Before.Grid.Lines))
	}
}

func TestDiffCardsStackPastFortyEightColumns(t *testing.T) {
	fits := strings.Repeat("x", 48)
	if p := DiffCards(Card{Command: "x"}, []byte(fits), []byte("y")); !p.SideBySide {
		t.Errorf("48 columns stack, want side by side")
	}
	if p := DiffCards(Card{Command: "x"}, []byte("y"), []byte(fits+"x")); p.SideBySide {
		t.Errorf("49 columns on one side sit side by side, want stacked")
	}
	if p := DiffCards(Card{Command: strings.Repeat("c", 47)}, []byte("y"), []byte("y")); p.SideBySide {
		t.Errorf("a 49-column command line sits side by side, want stacked")
	}
	if p := DiffCards(Card{Title: strings.Repeat("t", 47)}, []byte("y"), []byte("y")); p.SideBySide || p.After.Title == "" {
		t.Errorf("a 49-column title line sits side by side, or the title is lost")
	}
}
