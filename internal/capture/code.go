package capture

import (
	"image"
	"image/draw"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Call is a short program that calls a library, and what it printed.
type Call struct {
	// File is the program's name.
	File         string
	Code, Result []byte
}

// CallCard is a call ready to draw.
type CallCard struct {
	file   string
	code   []Line
	result []Line
	mark   Band
	cols   int
	rows   int
	// lines is how many lines the result has, before a pair evens them out.
	lines int
}

// numberCols is the room for a line's number and the gap after it.
const numberCols = 4

// arrow stands before the first line of the result.
const arrow = "→ "

// NewCallCard lays out one call.
func NewCallCard(c Call) CallCard {
	source := strings.Trim(string(c.Code), "\n")
	g := Parse(c.Result)
	// A program gives its secrets as strings and prints them bare, so a name on either side hides both.
	named := nameEnd(styled(source, textStyle{})) >= 0 || slices.ContainsFunc(g.Lines, func(l Line) bool { return nameEnd(styled(l.Text(), textStyle{})) >= 0 })
	out := CallCard{file: hideInProse(c.File), cols: soloColumns, code: colorCode(source, named)}
	if !g.hasText() {
		g = Grid{[]Line{colored("(nothing printed)", colorAt(palette.muted))}}
	}
	if named && g.hasText() && strings.TrimSpace(string(c.Result)) != "" {
		g = Grid{[]Line{colored(redacted, nil)}}
	}
	for i, l := range g.Lines {
		lead := colored(strings.Repeat(" ", len([]rune(arrow))), nil)
		if i == 0 {
			lead = colored(arrow, colorAt(palette.muted))
		}
		out.result = append(out.result, append(lead, hiddenLine(l)...))
	}
	out.lines = len(out.result)
	out.rows = out.height()
	return out
}

// NewCallPair lays out a call before and after, both results marked when they differ, side by side when both fit.
func NewCallPair(before, after Call) (b, a CallCard, side bool) {
	b, a = NewCallCard(before), NewCallCard(after)
	if xOnly, yOnly := diffLines(b.result, a.result); len(bands(xOnly, Removed))+len(bands(yOnly, Added)) > 0 {
		b.mark, a.mark = Removed, Added
	}
	if side = b.width() <= pairColumns && a.width() <= pairColumns; side {
		b.cols, a.cols = pairColumns, pairColumns
	}
	b.rows = max(b.height(), a.height())
	a.rows = b.rows
	return b, a, side
}

// Describe names the call and its result, for its alt text.
func (c CallCard) Describe() string {
	first := strings.TrimSpace(c.result[0][len([]rune(arrow)):].Text())
	if r := []rune(first); len(r) > 60 {
		first = string(r[:59]) + "…"
	}
	if c.lines > 1 {
		first += " and " + strconv.Itoa(c.lines-1) + " more"
	}
	return c.file + " prints " + first
}

// Marked reports whether the result differs from the other side's.
func (c CallCard) Marked() bool { return c.mark != Unmarked }

func (c CallCard) width() int {
	return max(numberCols+Grid{c.code}.Width(), Grid{c.result}.Width())
}

func (c CallCard) height() int {
	return outputRows(Grid{c.code}, c.cols-numberCols) + outputRows(Grid{c.result}, c.cols)
}

// hiddenLine is l with its secrets hidden; a line that held one loses its colors.
func hiddenLine(l Line) Line {
	if hidden := hideInText(l.Text()); hidden != l.Text() {
		return colored(hidden, nil)
	}
	return l
}

var (
	codeTokens = regexp.MustCompile("(?m)" + redacted + `|//.*$|/\*(?s:.*?)\*/|"""(?s:.*?)"""|'''(?s:.*?)'''|"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'|` + "`[^`]*`" + `|[\p{L}_$][\p{L}\p{N}_$]*|\d[\w.]*|\s+|.`)
	keywords   = wordSet("import from export default const let var function func fn def class struct interface type enum return if else elif for while do switch case break continue new await async yield try catch except finally throw throws raise with as in of is not and or package use using namespace public private protected static final void mut pub impl match end begin then require lambda defer go val")
	constants  = wordSet("true false null nil None True False undefined NaN this self")
)

func wordSet(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

// colorCode colors what most languages share: strings, comments, numbers, keywords and calls. When named, because the
// program names a secret, its strings, comments and numbers are hidden.
func colorCode(code string, named bool) []Line {
	lines := []Line{nil}
	for rest := code; rest != ""; {
		token := codeTokens.FindString(rest)
		if named && (token == "\"" || token == "'" || token == "`") {
			// A string left open may hold a value too.
			token, _, _ = strings.Cut(rest, "\n")
		}
		// A "#" inside a word, as in this.#field, starts no comment.
		if before := code[:len(code)-len(rest)]; rest[0] == '#' && strings.TrimRight(before, " \t\n") == before && before != "" {
			token = "#"
		} else if rest[0] == '#' {
			token, _, _ = strings.Cut(rest, "\n")
		}
		rest = rest[len(token):]
		ink, value := palette.fg, false
		switch trimmed := strings.TrimSpace(token); {
		case trimmed == "":
		case strings.HasPrefix(trimmed, "//") && len(trimmed) > 1, strings.HasPrefix(trimmed, "/*") && len(trimmed) > 1, trimmed[0] == '#' && len(trimmed) > 1:
			ink, value = palette.muted, true
		case strings.ContainsRune("\"'`", rune(trimmed[0])) && len(trimmed) > 1:
			ink, value = palette.ansi[2], true
		case unicode.IsDigit(rune(trimmed[0])) || constants[trimmed]:
			ink, value = palette.ansi[3], !constants[trimmed]
		case keywords[trimmed]:
			ink = palette.ansi[5]
		case (unicode.IsLetter([]rune(token)[0]) || token[0] == '_') && strings.HasPrefix(rest, "("):
			ink = palette.ansi[4]
		}
		if named && value {
			lines[len(lines)-1] = append(lines[len(lines)-1], colored(redacted, nil)...)
			continue
		}
		for i, part := range strings.Split(strings.ReplaceAll(token, "\t", "    "), "\n") {
			if i > 0 {
				lines = append(lines, nil)
			}
			if part != "" {
				lines[len(lines)-1] = append(lines[len(lines)-1], colored(part, colorAt(ink))...)
			}
		}
	}
	return lines
}

// Render draws the code over its result in a window.
func (c CallCard) Render() *image.NRGBA {
	l, line := newLayout(Card{}), borderPx*scale
	pad := padPx * scale
	width := windowWidth()
	if c.cols != soloColumns {
		width = 2*pad + c.cols*l.cellW - 2*line
	}
	codeRows := outputRows(Grid{c.code}, c.cols-numberCols)
	img, body := newWindow(width, 4*pad+line+c.rows*l.lineH, barLabel{icon: codeIcon, name: c.file, nameInk: palette.path})
	fs := faces(fontSize * scale)
	x, y := body.Min.X+pad-line, body.Min.Y+pad
	for i, text := range c.code {
		drawTextAt(img, l, fs, image.Pt(x, y), colored(strconv.Itoa(i+1), colorAt(palette.ansi[0])))
		for _, part := range wrap(veiled(text), c.cols-numberCols) {
			drawTextAt(img, l, fs, image.Pt(x+numberCols*l.cellW, y), part)
			y += l.lineH
		}
	}
	y = body.Min.Y + 2*pad + codeRows*l.lineH
	draw.Draw(img, image.Rect(body.Min.X, y, body.Max.X, y+line), image.NewUniform(colorAt(palette.tag)), image.Point{}, draw.Src)
	y += line + pad
	for _, text := range c.result {
		for _, part := range wrap(veiled(text), c.cols) {
			if c.mark != Unmarked {
				markRow(img, body, image.Rect(body.Min.X, y, body.Max.X, y+l.lineH), c.mark, true)
			}
			drawTextAt(img, l, fs, image.Pt(x, y), part)
			y += l.lineH
		}
	}
	return img
}
