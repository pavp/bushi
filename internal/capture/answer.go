package capture

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// glyph is one character of an answer and how it is set.
type glyph struct {
	r     rune
	style textStyle
}

type textStyle struct {
	bold, code bool
	// veiled glyphs spell a hidden secret and are drawn as a blur.
	veiled bool
}

// passage is one paragraph, list item, heading or code block of an answer.
type passage struct {
	text []glyph
	// marker is a list item's bullet or number, drawn before its text.
	marker string
	// level is how deep a list item is nested.
	level int
	// block is set for a code block, whose lines keep their spaces.
	block bool
}

func (p passage) plain() string { return plainText(p.text) }

func plainText(text []glyph) string {
	var b strings.Builder
	for _, g := range text {
		b.WriteRune(g.r)
	}
	return b.String()
}

var (
	fenceLine   = regexp.MustCompile("^\\s*(```+|~~~+)([^`]*)$")
	headingLine = regexp.MustCompile(`^ {0,3}#{1,6}\s+(.*?)(?:\s+#+)?\s*$`)
	itemLine    = regexp.MustCompile(`^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$`)
	tableLine   = regexp.MustCompile(`^\s*\|.*\|\s*$`)
)

// parseAnswer reads an answer's Markdown, its secrets hidden; Markdown it does not know stays as written.
func parseAnswer(answer string) []passage {
	var (
		out     []passage
		raw     []string
		current passage
	)
	flush := func() {
		if len(raw) == 0 {
			return
		}
		text := strings.Join(raw, "\n")
		if current.block {
			current.text = styled(text, textStyle{code: true})
		} else {
			current.text = append(current.text, inline(text)...)
		}
		out, raw, current = append(out, current), nil, passage{}
	}
	lines := strings.Split(strings.Trim(strings.NewReplacer("\r\n", "\n", "\t", "    ").Replace(answer), "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		inTable := current.block && len(raw) > 0
		if m := fenceLine.FindStringSubmatch(line); m != nil {
			flush()
			for i++; i < len(lines) && !closesFence(lines[i], m[1]); i++ {
				raw = append(raw, lines[i])
			}
			current.block = true
			flush()
		} else if tableLine.MatchString(line) {
			if !inTable {
				flush()
			}
			current.block, raw = true, append(raw, strings.TrimSpace(line))
		} else if strings.TrimSpace(line) == "" {
			flush()
		} else if m := headingLine.FindStringSubmatch(line); m != nil {
			flush()
			out = append(out, passage{text: bolded(inline(m[1]))})
		} else if m := itemLine.FindStringSubmatch(line); m != nil {
			flush()
			current.marker, current.level = m[2], len(m[1])/2
			if !unicode.IsDigit(rune(m[2][0])) {
				current.marker = "•"
			}
			raw = []string{m[3]}
		} else {
			if inTable {
				flush()
			}
			raw = append(raw, strings.TrimSpace(line))
		}
	}
	flush()
	return hidePassages(out)
}

func closesFence(line, fence string) bool {
	line = strings.TrimSpace(line)
	return len(line) >= len(fence) && strings.Trim(line, fence[:1]) == ""
}

func styled(text string, s textStyle) []glyph {
	var out []glyph
	for _, r := range text {
		out = append(out, glyph{r, s})
	}
	return out
}

func bolded(text []glyph) []glyph {
	for i := range text {
		text[i].style.bold = true
	}
	return text
}

// inline reads the bold, emphasis and code marks of a paragraph. A mark with no partner is text; emphasis loses its marks
// and is set as the rest.
func inline(text string) []glyph {
	var (
		out        []glyph
		bold, emph bool
		r          = []rune(text)
	)
	for i := 0; i < len(r); i++ {
		rest := r[i:]
		switch {
		case r[i] == '\\' && len(rest) > 1 && strings.ContainsRune("\\`*_{}[]()#+-.!|<>", r[i+1]):
			i++
			out = append(out, glyph{r[i], textStyle{bold: bold}})
		case r[i] == '`':
			n := 1
			for n < len(rest) && rest[n] == '`' {
				n++
			}
			ticks := strings.Repeat("`", n)
			code, _, closed := strings.Cut(string(rest[n:]), ticks)
			if !closed {
				out = append(out, styled(ticks, textStyle{bold: bold})...)
				i += n - 1
				continue
			}
			if inner := strings.TrimSpace(code); n > 1 && inner != "" {
				out = append(out, styled(inner, textStyle{bold: bold, code: true})...)
			} else {
				out = append(out, styled(code, textStyle{bold: bold, code: true})...)
			}
			i += 2*n + len([]rune(code)) - 1
		case len(rest) > 1 && r[i] == '*' && r[i+1] == '*' && (bold || opens(r, i, 2)):
			bold = !bold
			i++
		case r[i] == '*' && (emph || opens(r, i, 1)):
			emph = !emph
		default:
			out = append(out, glyph{r[i], textStyle{bold: bold}})
		}
	}
	return out
}

// opens reports whether the n stars at i start marked text: a word follows, none comes before, and as many stars close it.
func opens(r []rune, i, n int) bool {
	if i > 0 && (unicode.IsLetter(r[i-1]) || unicode.IsDigit(r[i-1])) || i+n >= len(r) || unicode.IsSpace(r[i+n]) {
		return false
	}
	for j := i + n + 1; j+n <= len(r); j++ {
		if r[j] != '*' || unicode.IsSpace(r[j-1]) {
			continue
		}
		run := 1
		for j+run < len(r) && r[j+run] == '*' {
			run++
		}
		if run == n || run == 3 {
			return true
		}
		j += run - 1
	}
	return false
}

// hidePassages hides the secrets of each passage as it reads without its marks, and all of one that follows a name left
// waiting for its value, as in "the token is:".
func hidePassages(ps []passage) []passage {
	waiting := false
	for i, p := range ps {
		text := p.plain()
		hidden := hideInText(text)
		if waiting || p.block && tableNamesSecret(text) {
			hidden = redacted
		}
		waiting = awaitsSecret(text)
		if hidden != text || strings.Contains(text, redacted) {
			ps[i].text = restyled(p.text, hidden)
		}
	}
	return ps
}

// lastName is what the last line of a text says before its closing ":" or "=", a verb such as "is" aside.
var lastName = regexp.MustCompile(`(\S+(?:\s+key)?)(?:\s+(?:is|was|es|era))?\s*[:=]$`)

// awaitsSecret reports whether text ends naming a secret whose value comes next.
func awaitsSecret(text string) bool {
	m := lastName.FindStringSubmatch(strings.TrimSpace(text))
	return m != nil && (secretName(m[1]) || spacedKey.MatchString(text[strings.LastIndexByte(text, '\n')+1:]))
}

// tableNamesSecret reports whether a cell of a Markdown table is a secret's name; its value may be in any other cell.
func tableNamesSecret(text string) bool {
	return tableLine.MatchString(strings.SplitN(text, "\n", 2)[0]) && slices.ContainsFunc(strings.FieldsFunc(text, func(r rune) bool { return r == '|' || r == '\n' }), secretName)
}

// restyled sets hidden, what is left of from once its secrets are hidden, in the styles from had.
func restyled(from []glyph, hidden string) []glyph {
	var out []glyph
	plain := []rune(plainText(from))
	at := 0
	for i, part := range strings.Split(hidden, redacted) {
		if i > 0 {
			out = append(out, styled(redacted, textStyle{veiled: true})...)
		}
		kept := []rune(part)
		if len(kept) == 0 {
			continue
		}
		start := indexRunes(plain[at:], kept)
		if start < 0 {
			out = append(out, styled(part, textStyle{})...)
			continue
		}
		out = append(out, from[at+start:at+start+len(kept)]...)
		at += start + len(kept)
	}
	return out
}

func indexRunes(in, find []rune) int {
	for i := 0; i+len(find) <= len(in); i++ {
		if slices.Equal(in[i:i+len(find)], find) {
			return i
		}
	}
	return -1
}
