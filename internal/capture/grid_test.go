package capture

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func lineText(t *testing.T, g Grid, i int) string {
	t.Helper()
	if i >= len(g.Lines) {
		t.Fatalf("line %d missing, grid has %d lines", i, len(g.Lines))
	}
	return g.Lines[i].Text()
}

func TestParsePlainLines(t *testing.T) {
	g := Parse([]byte("ok  internal/a\r\nFAIL internal/b\n"))
	if len(g.Lines) != 2 {
		t.Fatalf("lines = %d, want 2 (trailing newline adds no line)", len(g.Lines))
	}
	if got := lineText(t, g, 0); got != "ok  internal/a" {
		t.Errorf("line 0 = %q", got)
	}
	if got := lineText(t, g, 1); got != "FAIL internal/b" {
		t.Errorf("line 1 = %q", got)
	}
	if g.Width() != 15 {
		t.Errorf("width = %d, want 15", g.Width())
	}
}

func TestParseKeepsBlankLinesInside(t *testing.T) {
	g := Parse([]byte("a\n\nb"))
	if len(g.Lines) != 3 || lineText(t, g, 1) != "" {
		t.Fatalf("lines = %d, want a, blank, b", len(g.Lines))
	}
}

func TestParseSGRStyles(t *testing.T) {
	in := "\x1b[1;31mE\x1b[0m" + // bold red
		"\x1b[2mD\x1b[22m" + // dim, then normal
		"\x1b[92mB" + // bright green
		"\x1b[38;5;208mI" + // 256-color
		"\x1b[38;2;10;20;30;48;2;1;2;3mT" + // true color fg and bg
		"\x1b[39;49mN" + // default colors
		"\x1b[4;7mU\x1b[mR" // underline and reverse, then an empty SGR resets
	g := Parse([]byte(in))
	cells := g.Lines[0]
	if cells.Text() != "EDBITNUR" {
		t.Fatalf("text = %q", cells.Text())
	}
	want := []Style{
		{FG: ansi.BasicColor(1), Bold: true},
		{Dim: true},
		{FG: ansi.BasicColor(10)},
		{FG: ansi.IndexedColor(208)},
		{FG: color.RGBA{10, 20, 30, 0xff}, BG: color.RGBA{1, 2, 3, 0xff}},
		{},
		{Underline: true, Reverse: true},
		{},
	}
	for i, w := range want {
		if got := cells[i].Style; !sameStyle(got, w) {
			t.Errorf("cell %d %q style = %+v, want %+v", i, cells[i].Text, got, w)
		}
	}
}

func TestParseCarriageReturnOverwrites(t *testing.T) {
	g := Parse([]byte("progress 10%\rprogress 100%\ndone"))
	if got := lineText(t, g, 0); got != "progress 100%" {
		t.Errorf("line 0 = %q, want the last write", got)
	}
	g = Parse([]byte("abcdef\rXY"))
	if got := lineText(t, g, 0); got != "XYcdef" {
		t.Errorf("partial overwrite = %q, want XYcdef", got)
	}
}

func TestParseTabsAndWideRunes(t *testing.T) {
	g := Parse([]byte("a\tb\n界x"))
	if got := lineText(t, g, 0); got != "a       b" {
		t.Errorf("tab line = %q, want b at column 8", got)
	}
	if g.Lines[1][0].Width != 2 || g.Lines[1].Width() != 3 {
		t.Errorf("wide rune width = %d, line width = %d, want 2 and 3", g.Lines[1][0].Width, g.Lines[1].Width())
	}
	if g.Width() != 9 {
		t.Errorf("grid width = %d, want 9", g.Width())
	}
}

func TestParseDropsOtherSequences(t *testing.T) {
	in := "\x1b[?25l\x1b]8;;https://x.test\x1b\\link\x1b]8;;\x1b\\\x1b[6n!\a"
	g := Parse([]byte(in))
	if got := lineText(t, g, 0); got != "link!" {
		t.Errorf("text = %q, want only printable text", got)
	}
}

func TestParseBoundsCursorMoves(t *testing.T) {
	g := Parse([]byte(strings.Repeat("\x1b[999C\x1b[999Bx", 2000)))
	if len(g.Lines) > terminalRows || g.Width() > soloColumns {
		t.Errorf("%d lines of %d columns, want at most the terminal's %d and %d", len(g.Lines), g.Width(), terminalRows, soloColumns)
	}
}

func sameStyle(a, b Style) bool {
	return sameColor(a.FG, b.FG) && sameColor(a.BG, b.BG) && a.Bold == b.Bold && a.Dim == b.Dim &&
		a.Italic == b.Italic && a.Underline == b.Underline && a.Reverse == b.Reverse
}

func sameColor(a, b color.Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a == b
}

func TestParseDrawsTheFinalScreenOfRepaintedOutput(t *testing.T) {
	wide := strings.Repeat("0123456789", 12)
	var tallLines []string
	for i := range 60 {
		tallLines = append(tallLines, fmt.Sprint("line ", i))
	}
	tall := strings.Join(tallLines, "\n") + "\n"
	for _, tc := range []struct {
		name, in string
		want     []string
	}{
		{"progress over two lines", "a 10%\nb 10%\n\x1b[2A\x1b[2Ka 100%\n\x1b[2Kb 100%\ndone\n", []string{"a 100%", "b 100%", "done"}},
		{"erase to the end", "loading...\r\x1b[Kok\n", []string{"ok"}},
		{"erase to the end from the middle", "abcdef\x1b[3D\x1b[0K\n", []string{"abc"}},
		{"erase to the start", "abcdef\x1b[3D\x1b[1K\n", []string{"    ef"}},
		{"erase below", "one\ntwo\nthree\x1b[1F\x1b[Jend", []string{"one", "end"}},
		{"clear the screen", "old\nold\x1b[2J\x1b[Hnew\n", []string{"new"}},
		{"column", "abc\x1b[1GX\x1b[5GY", []string{"Xbc Y"}},
		{"moves past the edges", "x\x1b[9A\x1b[9Dy\x1b[1Bz", []string{"y", " z"}},
		{"right over blank cells", "a\x1b[2Cb", []string{"a  b"}},
		{"line wider than the terminal", "kept\n" + wide + "\x1b[2K\x1b[1A\x1b[2K\x1b[Gok\ndone\n", []string{"kept", "ok", "done"}},
		{"wide line left alone", wide + "\nb 1%\x1b[1G\x1b[Kb 2%\n", []string{wide, "b 2%"}},
		{"new line below an erased wide one", wide + "\x1b[1A\x1b[2K\x1b[Gok\nnext\n", []string{"ok", "next" + wide[92:]}},
		{"exactly as wide as the terminal", "kept\n" + wide[:88] + "\x1b[2K\x1b[Gok\n", []string{"kept", "ok"}},
		{"aligned to the right edge", "\x1b[999C\x1b[3D[ok]", []string{strings.Repeat(" ", 84) + "[ok]"}},
		{"columns after a wide rune", "界x\x1b[3Gy", []string{"界y"}},
		{"half of a wide rune", "界\x1b[2Gy", []string{" y"}},
		{"cleared after more than a screen", tall + "\x1b[2J\x1b[Hend", append(slices.Clone(tallLines[:11]), "end")},
		{"cleared with its history", tall + "\x1b[H\x1b[2J\x1b[3Jend", []string{"end"}},
		{"up past the top of the screen", tall + "\x1b[99A\x1b[Kup\x1b[J", append(slices.Clone(tallLines[:11]), "up")},
	} {
		if got := texts(Parse([]byte(tc.in)).Lines); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
