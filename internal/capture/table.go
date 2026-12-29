package capture

import (
	"encoding/csv"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Table is saved rows under a header, their secrets still in them.
type Table struct {
	Header []string
	Rows   [][]string
}

// Table measures at 1x.
const (
	cellPadPx = 7
	// minColumn is the narrowest a column gets, in characters.
	minColumn = 6
)

var (
	// aligned is the rule a database client draws under a header it aligned for reading.
	aligned      = regexp.MustCompile(`^[\s|+-]*-{2,}[\s|+-]*$`)
	columnHeader = regexp.MustCompile(`(?i)^(column|column[_ ]name|field|cid)$`)
	// keyHeader heads the names of a table of names and values.
	keyHeader = regexp.MustCompile(`(?i)(name|key|setting|field|column|variable|option|property|param|parameter|config|data|label)$`)
	// harmless heads what tells no secret in a row that names one.
	harmless = regexp.MustCompile(`(?i)^(c?id|pk|type|data_?type|(is_?)?null(able)?|not_?null|primary_?key|length|table(_?name)?|schema(_?name)?|(created|updated|expires)_?at)$`)
	callCell = regexp.MustCompile(`^[\w.]+\(.*\)$`)
	boolCell = regexp.MustCompile(`(?i)^(true|false)$`)
)

// ParseTable reads rows saved as CSV or as tab-separated text, the first one their header.
func ParseTable(saved []byte) (Table, error) {
	if exit := SavedExit(saved); exit != nil && *exit != 0 {
		return Table{}, fmt.Errorf("the command that printed it failed with exit %d", *exit)
	}
	text := strings.Trim(strings.ReplaceAll(ansi.Strip(string(saved)), "\r\n", "\n"), "\n")
	lines := strings.Split(text, "\n")
	if strings.TrimSpace(text) == "" {
		return Table{}, errors.New("it is empty; save the rows with their header")
	}
	if strings.HasPrefix(text, "+--") || len(lines) > 1 && aligned.MatchString(lines[1]) {
		return Table{}, errors.New("its columns are aligned for reading; save them as CSV or tab-separated, as psql --csv, sqlite3 -csv -header and mysql --batch do")
	}
	var rows [][]string
	if strings.Contains(lines[0], "\t") {
		for _, line := range lines {
			rows = append(rows, strings.Split(line, "\t"))
		}
	} else {
		r := csv.NewReader(strings.NewReader(text))
		r.FieldsPerRecord = -1
		var err error
		if rows, err = r.ReadAll(); err != nil {
			return Table{}, err
		}
	}
	if len(rows[0]) == 1 && strings.ContainsAny(rows[0][0], ";|") {
		return Table{}, errors.New("its values are not separated by commas or tabs")
	}
	for i, row := range rows {
		if len(row) != len(rows[0]) {
			return Table{}, fmt.Errorf("row %d has %d values and the header %d", i, len(row), len(rows[0]))
		}
	}
	return Table{rows[0], rows[1:]}, nil
}

// shown is the table with its secrets hidden: all under a header named like one, and in a row that
// names one all but its key and what tells nothing.
func (t Table) shown() Table {
	out := Table{}
	for _, h := range t.Header {
		out.Header = append(out.Header, hideInText(h))
	}
	for _, row := range t.Rows {
		named, key, keys := false, -1, 0
		for i, v := range row {
			if secretName(v) && !countWord.MatchString(v) || nameEnd(styled(v, textStyle{})) >= 0 {
				named = true
				if keyHeader.MatchString(t.Header[i]) {
					key, keys = i, keys+1
				}
			}
		}
		if keys > 1 {
			// One of the names may be the other's value.
			key = -1
		}
		cells := make([]string, len(row))
		for i, v := range row {
			if cells[i] = hideInProse(v); i == key && !strings.ContainsAny(v, " \n") {
				cells[i] = hideInText(v)
			}
			if h := t.Header[i]; strings.ToLower(v) != "null" && (hides(h, v) || named && i != key && !harmless.MatchString(h) && hides("secret", v)) {
				cells[i] = redacted
			}
		}
		out.Rows = append(out.Rows, cells)
	}
	return out
}

// TableCard is a table ready to draw: what it shows, its column widths and its marked rows.
type TableCard struct {
	name  string
	table Table
	cols  []int
	marks map[int]Band
}

// NewTableCard lays out one table called name.
func NewTableCard(name string, t Table) (TableCard, error) {
	c := TableCard{name: hideInText(name), table: t.shown()}
	var err error
	c.cols, err = columnWidths(c.table)
	return c, err
}

// NewTablePair lays out a table before and after, its columns alike and the rows only one side has marked.
func NewTablePair(name string, before, after Table) (b, a TableCard, err error) {
	if b, err = NewTableCard(name, before); err != nil {
		return b, a, err
	}
	if a, err = NewTableCard(name, after); err != nil {
		return b, a, err
	}
	if len(before.Header) == len(after.Header) {
		both := Table{b.table.Header, slices.Concat(b.table.Rows, [][]string{a.table.Header}, a.table.Rows)}
		if b.cols, err = columnWidths(both); err != nil {
			return b, a, err
		}
		a.cols = b.cols
	}
	bOnly, aOnly := diffLines(rowLines(before), rowLines(after))
	b.marks, a.marks = bands(bOnly, Removed), bands(aOnly, Added)
	return b, a, nil
}

// rowLines are the rows as saved, so a changed secret still marks its row.
func rowLines(t Table) []Line {
	var out []Line
	for _, row := range t.Rows {
		var l Line
		for i, v := range row {
			l = append(l, Cell{Text: t.Header[i] + "\x00" + v})
		}
		out = append(out, l)
	}
	return out
}

// Changed is how many rows are marked.
func (c TableCard) Changed() int { return len(c.marks) }

// Count says how many rows the table has, or columns when each row describes one.
func (c TableCard) Count() string {
	n, what := len(c.table.Rows), "row"
	if columnHeader.MatchString(c.table.Header[0]) {
		what = "column"
	}
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// Describe names the table and its size, for its alt text.
func (c TableCard) Describe() string { return "Table " + c.name + ", " + c.Count() }

// columnWidths gives each column of t its room in characters: equal parts when every value fits its own, else what each
// needs, and when that is too much the widest give way and wrap.
func columnWidths(t Table) ([]int, error) {
	n, l := len(t.Header), newLayout(Card{})
	room := (windowWidth() - 2*n*padPx*scale) / l.cellW
	if room < n*minColumn {
		most := windowWidth() / (2*padPx*scale + minColumn*l.cellW)
		return nil, fmt.Errorf("it has %d columns and %d fit; save only the ones that show the change", n, most)
	}
	cols, sum := make([]int, n), 0
	for i := range cols {
		cols[i] = minColumn
		for _, row := range slices.Concat([][]string{t.Header}, t.Rows) {
			cols[i] = max(cols[i], cellGrid(row[i]).Width())
		}
		sum += cols[i]
	}
	if slices.Max(cols) <= room/n {
		return slices.Repeat([]int{room / n}, n), nil
	}
	for ; sum > room; sum-- {
		cols[slices.Index(cols, slices.Max(cols))]--
	}
	for i := range cols {
		cols[i] += (room - sum) / n
	}
	return cols, nil
}

// cellGrid is a value as it is drawn: a dash for none, and calls, true and false told apart from text.
func cellGrid(value string) Grid {
	ink := palette.fg
	switch trimmed := strings.TrimSpace(value); {
	case trimmed == "":
		value, ink = "—", palette.muted
	case strings.EqualFold(trimmed, "null") || callCell.MatchString(trimmed):
		ink = palette.muted
	case boolCell.MatchString(trimmed):
		ink = palette.ansi[3]
	}
	g := Parse([]byte(value))
	for _, l := range g.Lines {
		for i := range l {
			l[i].Style = Style{FG: colorAt(ink)}
		}
	}
	return g
}

// Render draws the table edge to edge in a window.
func (c TableCard) Render() *image.NRGBA {
	l, line := newLayout(Card{}), borderPx*scale
	grids := [][]Grid{nil}
	for _, h := range c.table.Header {
		grids[0] = append(grids[0], Grid{[]Line{colored(h, colorAt(palette.muted))}})
	}
	for _, row := range c.table.Rows {
		var cells []Grid
		for _, v := range row {
			cells = append(cells, cellGrid(v))
		}
		grids = append(grids, cells)
	}
	if len(c.table.Rows) == 0 {
		grids = append(grids, []Grid{{[]Line{colored("(no rows)", colorAt(palette.muted))}}})
	}
	heights, total := make([]int, len(grids)), -line
	for r, cells := range grids {
		rows := 1
		for i, g := range cells {
			rows = max(rows, outputRows(g, c.cols[i]))
		}
		heights[r] = 2*cellPadPx*scale + rows*l.lineH + line
		total += heights[r]
	}

	img, body := newWindow(windowWidth(), total, barLabel{icon: gridIcon, name: c.name, nameInk: palette.path, tag: c.Count(), fill: palette.tag, tagInk: palette.tagText})
	fs := faces(fontSize * scale)
	y := body.Min.Y
	for r, cells := range grids {
		row := image.Rect(body.Min.X, y, body.Max.X, y+heights[r]-line)
		if mark := c.marks[r-1]; r > 0 && mark != Unmarked {
			markRow(img, body, row, mark, len(c.marks) < len(c.table.Rows))
		}
		if r+1 < len(grids) {
			draw.Draw(img, image.Rect(row.Min.X, row.Max.Y, row.Max.X, row.Max.Y+line), image.NewUniform(colorAt(palette.code)), image.Point{}, draw.Src)
		}
		x := row.Min.X + padPx*scale
		for i, g := range cells {
			at := 0
			for _, text := range g.Lines {
				for _, part := range wrap(veiled(text), c.cols[i]) {
					drawTextAt(img, l, fs, image.Pt(x, y+cellPadPx*scale+at*l.lineH), part)
					at++
				}
			}
			x += c.cols[i]*l.cellW + 2*padPx*scale
		}
		y += heights[r]
	}
	return img
}
