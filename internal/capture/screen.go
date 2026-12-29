package capture

import (
	"slices"

	"github.com/charmbracelet/x/ansi"
)

// screen is a terminal of terminalRows by soloColumns, the size Run gives commands, and all that scrolled off it.
// Commands count its rows when they repaint, so a line wider than it must take several.
type screen struct {
	rows     []screenRow
	top      int // first row still on the screen
	row, col int // col is soloColumns while a full row waits for its next cell to wrap
}

// screenRow holds one cell per column; the second column of a wide cell is an empty one.
type screenRow struct {
	cells     Line
	continues bool // the row above wrapped into this one
}

var blank = Cell{Text: " ", Width: 1}

// lines joins wrapped rows back into the lines the command printed, without the empty ones at the end.
func (s *screen) lines() []Line {
	var lines []Line
	for _, r := range s.rows {
		cells := slices.DeleteFunc(r.cells, func(c Cell) bool { return c.Width == 0 })
		if r.continues {
			last := &lines[len(lines)-1]
			*last = append(*last, cells...)
		} else {
			lines = append(lines, cells)
		}
	}
	for len(lines) > 1 && len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func (s *screen) put(c Cell) {
	if s.col+c.Width > soloColumns {
		s.nextRow(true)
	}
	l := &s.rows[s.row].cells
	for len(*l) < s.col+c.Width {
		*l = append(*l, blank)
	}
	end := s.col + c.Width
	if (*l)[s.col].Width == 0 {
		(*l)[s.col-1] = blank
	}
	if end < len(*l) && (*l)[end].Width == 0 {
		(*l)[end] = blank
	}
	clear((*l)[s.col:end])
	(*l)[s.col] = c
	s.col = end
}

func (s *screen) nextRow(wrapped bool) {
	s.moveTo(s.row+1, 0)
	s.rows[s.row].continues = wrapped
}

// moveTo puts the cursor on a row, scrolling when it is one below the screen.
func (s *screen) moveTo(row, col int) {
	for row >= len(s.rows) {
		s.rows = append(s.rows, screenRow{})
	}
	s.top = max(s.top, row-terminalRows+1)
	s.row, s.col = row, col
}

// repaint applies one cursor move or erase; moves stop at the edges of the screen.
func (s *screen) repaint(cmd ansi.Cmd, params ansi.Params) {
	if cmd.Prefix() != 0 || cmd.Intermediate() != 0 {
		return
	}
	arg := func(i, def int) int {
		if n, _, ok := params.Param(i, def); ok {
			return n
		}
		return def
	}
	n := max(arg(0, 1), 1)
	row, col := s.row, min(s.col, soloColumns-1)
	switch cmd.Final() {
	case 'A':
		row -= n
	case 'B':
		row += n
	case 'C':
		col += n
	case 'D':
		col -= n
	case 'E':
		row, col = row+n, 0
	case 'F':
		row, col = row-n, 0
	case 'G':
		col = n - 1
	case 'H', 'f':
		row, col = s.top+n-1, max(arg(1, 1), 1)-1
	case 'K':
		s.eraseLine(arg(0, 0))
		return
	case 'J':
		s.eraseScreen(arg(0, 0))
		return
	default:
		return
	}
	s.moveTo(min(max(row, s.top), s.top+terminalRows-1), min(max(col, 0), soloColumns-1))
}

// eraseLine clears the cursor's row from the cursor to its end (0), from its start through the cursor (1), or whole (2).
func (s *screen) eraseLine(mode int) {
	r := &s.rows[s.row]
	switch mode {
	case 0:
		r.cells = r.cells[:min(s.col, len(r.cells))]
	case 1:
		for i := range r.cells[:min(s.col+1, len(r.cells))] {
			r.cells[i] = blank
		}
		return
	case 2:
		r.cells = nil
	default:
		return
	}
	if len(r.cells) == 0 {
		r.continues = false
	}
	if s.row+1 < len(s.rows) {
		s.rows[s.row+1].continues = false
	}
}

// eraseScreen clears from the cursor to the end of the screen (0), from its start through the cursor (1), all of it
// (2), or what scrolled off it (3).
func (s *screen) eraseScreen(mode int) {
	switch mode {
	case 0:
		s.eraseLine(0)
		s.rows = s.rows[:s.row+1]
	case 1:
		clear(s.rows[s.top:s.row])
		s.eraseLine(1)
	case 2:
		clear(s.rows[s.top:])
	case 3:
		s.rows, s.row, s.top = s.rows[s.top:], s.row-s.top, 0
		s.rows[0].continues = false
	}
}
