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

func TestDiffCardsMarksChangedLines(t *testing.T) {
	p := DiffCards(Card{Command: "x"}, []byte("a\nb\nc"), []byte("a\nB\nc\nd"))
	if want := map[int]Band{1: Changed}; !maps.Equal(p.Before.Bands, want) {
		t.Errorf("before bands = %v, want %v", p.Before.Bands, want)
	}
	if want := map[int]Band{1: Changed, 3: Changed}; !maps.Equal(p.After.Bands, want) {
		t.Errorf("after bands = %v, want %v", p.After.Bands, want)
	}
}

func TestDiffCardsRedOnlyForChangedErrorLines(t *testing.T) {
	before := "\x1b[31merror: old\x1b[0m\nok"
	after := "\x1b[31merror: old\x1b[0m\n\x1b[91merror: \x1b[1mnew\x1b[0m\nok \x1b[31mred word\x1b[0m"
	p := DiffCards(Card{Command: "x"}, []byte(before), []byte(after))
	want := map[int]Band{1: Failed, 2: Changed}
	if !maps.Equal(p.After.Bands, want) {
		t.Errorf("after bands = %v, want %v (an unchanged error line keeps no band; one red word is not an error line)", p.After.Bands, want)
	}
}

func TestDiffCardsEqualSize(t *testing.T) {
	p := DiffCards(Card{Command: "x"}, []byte("short"), []byte("a much longer line\nand a second\nand a third"))
	b, a := Render(p.Before).Bounds(), Render(p.After).Bounds()
	if b != a {
		t.Errorf("before is %v, after is %v, want the same size", b.Size(), a.Size())
	}
	if len(p.Before.Grid.Lines) != 3 {
		t.Errorf("before has %d lines, want it padded to 3", len(p.Before.Grid.Lines))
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
