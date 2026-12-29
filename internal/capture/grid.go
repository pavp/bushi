// Package capture turns command output into images for PR evidence.
package capture

import (
	"image/color"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

const tabWidth = 8

// Style is the look of one cell as the command's SGR sequences left it; a nil color is the card's default.
type Style struct {
	FG, BG                                color.Color
	Bold, Dim, Italic, Underline, Reverse bool
}

// Cell is one grapheme and the columns it takes.
type Cell struct {
	Text  string
	Width int
	Style Style
	// Veiled cells spell a hidden secret and are drawn as a blur.
	Veiled bool
}

// Line is one row of cells.
type Line []Cell

// Text is the line's characters without styling.
func (l Line) Text() string {
	var b strings.Builder
	for _, c := range l {
		b.WriteString(c.Text)
	}
	return b.String()
}

// Width is the line's width in columns.
func (l Line) Width() int {
	w := 0
	for _, c := range l {
		w += c.Width
	}
	return w
}

// Grid is command output laid out as a terminal would show it.
type Grid struct {
	Lines []Line
}

// Width is the widest line's width in columns.
func (g Grid) Width() int {
	w := 0
	for _, l := range g.Lines {
		w = max(w, l.Width())
	}
	return w
}

// Parse lays out output with its SGR colors and attributes, following the carriage returns, cursor moves
// and erases that progress output repaints itself with; every other escape sequence is dropped.
func Parse(out []byte) Grid {
	var (
		s     = screen{rows: []screenRow{{}}}
		style Style
		state byte
		p     = ansi.NewParser()
	)
	for len(out) > 0 {
		seq, width, n, next := ansi.DecodeSequence(out, state, p)
		state, out = next, out[n:]
		switch {
		case len(seq) == 0:
		case seq[0] == '\n':
			s.nextRow(false)
		case seq[0] == '\r':
			s.col = 0
		case seq[0] == '\t':
			for {
				s.put(Cell{Text: " ", Width: 1, Style: style})
				if s.col%tabWidth == 0 {
					break
				}
			}
		case seq[0] == '\b':
			s.col = max(s.col-1, 0)
		case seq[0] == 0x1b:
			if isSGR(seq, ansi.Cmd(p.Command())) {
				style.apply(p.Params())
			} else if len(seq) > 2 && seq[1] == '[' {
				s.repaint(ansi.Cmd(p.Command()), p.Params())
			}
		case seq[0] < 0x20 || seq[0] == 0x7f:
		case width > 0:
			s.put(Cell{Text: string(seq), Width: width, Style: style})
		}
	}
	return Grid{Lines: s.lines()}
}

func isSGR(seq []byte, cmd ansi.Cmd) bool {
	return len(seq) > 2 && seq[1] == '[' && cmd.Final() == 'm' && cmd.Prefix() == 0 && cmd.Intermediate() == 0
}

// apply updates s by one SGR sequence's parameters.
func (s *Style) apply(params ansi.Params) {
	if len(params) == 0 {
		*s = Style{}
		return
	}
	for i := 0; i < len(params); i++ {
		switch p := params[i].Param(0); {
		case p == 38 || p == 48:
			var c color.Color
			n := ansi.ReadStyleColor(params[i:], &c)
			if n == 0 {
				return
			}
			if p == 38 {
				s.FG = c
			} else {
				s.BG = c
			}
			i += n - 1
			continue
		case p == 0:
			*s = Style{}
		case p == 1:
			s.Bold = true
		case p == 2:
			s.Dim = true
		case p == 3:
			s.Italic = true
		case p == 4:
			s.Underline = true
		case p == 7:
			s.Reverse = true
		case p == 22:
			s.Bold, s.Dim = false, false
		case p == 23:
			s.Italic = false
		case p == 24:
			s.Underline = false
		case p == 27:
			s.Reverse = false
		case p >= 30 && p <= 37:
			s.FG = ansi.BasicColor(p - 30)
		case p == 39:
			s.FG = nil
		case p >= 40 && p <= 47:
			s.BG = ansi.BasicColor(p - 40)
		case p == 49:
			s.BG = nil
		case p >= 90 && p <= 97:
			s.FG = ansi.BasicColor(p - 90 + 8)
		case p >= 100 && p <= 107:
			s.BG = ansi.BasicColor(p - 100 + 8)
		}
		// Sub-parameters, such as the style in 4:3, belong to the parameter just read.
		for i+1 < len(params) && params[i].HasMore() {
			i++
		}
	}
}
