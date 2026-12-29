package capture

import "slices"

const hang = 2

// wrap splits l into rows of at most cols columns, breaking at spaces when it can; the rows after the first are
// indented a little more than l, so they read as its continuation.
func wrap(l Line, cols int) []Line {
	lead := 0
	for lead < len(l) && l[lead].Text == " " {
		lead++
	}
	indent := lead
	if indent > cols/2 {
		indent = 0
	}
	var rows []Line
	for start := lead; l.Width() > cols; start = indent + hang {
		cut, width := 0, 0
		for cut < len(l) && width+l[cut].Width <= cols {
			width += l[cut].Width
			cut++
		}
		end := cut
		for i := cut; i > start; i-- {
			if l[i].Text == " " {
				end = i
				break
			}
		}
		rest := end
		for rest < len(l) && l[rest].Text == " " {
			rest++
		}
		rows = append(rows, l[:end])
		if rest == len(l) {
			return rows
		}
		l = slices.Concat(slices.Repeat(Line{{Text: " ", Width: 1}}, indent+hang), l[rest:])
	}
	return append(rows, l)
}

// outputRows is how many rows g takes once its lines wrap at cols.
func outputRows(g Grid, cols int) int {
	n := 0
	for _, l := range g.Lines {
		n += len(wrap(l, cols))
	}
	return n
}
