package capture

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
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
	// heading is set for a title.
	heading bool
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
	// tableDelimiter is the line under a table's header, its outer pipes left out or not.
	tableDelimiter = regexp.MustCompile(`(?m)^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)+\|?\s*$`)
	tableLine      = regexp.MustCompile(`^\s*\|.*\|\s*$`)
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
			current = passage{}
			return
		}
		text := strings.Join(raw, "\n")
		current.block = current.block || tableDelimiter.MatchString(text)
		if current.block {
			current.text = styled(text, textStyle{code: true})
		} else {
			current.text = append(current.text, inline(text)...)
		}
		out, raw, current = append(out, current), nil, passage{}
	}
	lines := strings.Split(strings.Trim(strings.NewReplacer("\r\n", "\n", "\t", "    ").Replace(ansi.Strip(answer)), "\n"), "\n")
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
			out = append(out, passage{text: bolded(inline(m[1])), heading: true})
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

// hidePassages hides the secrets of each passage as it reads without its marks. A line that names one and ends in ":" or
// "=", or a heading that ends naming one, hides the passage after it and the whole list or run of code blocks it starts.
func hidePassages(ps []passage) []passage {
	waiting, started := false, false
	for i, p := range ps {
		text := p.plain()
		if waiting && started && p.marker == "" && !p.block && len(strings.Fields(text)) > 1 {
			waiting = false
		}
		switch {
		case waiting || p.block && tableNamesSecret(text):
			ps[i].text = restyled(p.text, redacted)
			started = true
		case p.block:
			ps[i].text = hideFlags(hideNested(restyled(p.text, hideInText(text))))
		default:
			ps[i].text = hideFlags(hideNamed(restyled(p.text, hideInText(text))))
		}
		if awaitsSecret(text, p.heading) {
			waiting, started = true, false
		}
	}
	return ps
}

// awaitsSecret reports whether text ends naming a secret whose value comes next.
func awaitsSecret(text string, heading bool) bool {
	line := strings.TrimSpace(text[strings.LastIndexByte(text, '\n')+1:])
	if heading {
		words := strings.Fields(strings.TrimRight(line, ":="))
		return len(words) > 0 && (secretName(words[len(words)-1]) || spacedKey.MatchString(strings.Join(words[max(0, len(words)-2):], " ")))
	}
	return (strings.HasSuffix(line, ":") || strings.HasSuffix(line, "=")) && nameEnd(styled(line, textStyle{})) >= 0
}

var (
	nameWord = regexp.MustCompile(`[\p{L}\p{N}_.\-]+`)
	// verb joins a secret's name to its value in a sentence.
	verb = regexp.MustCompile(`(?i)^(is|are|was|were|be|es|son|era|será|to|as)$`)
	// valueLike is a word no sentence has: a digit, a symbol or a capital inside it.
	valueLike = regexp.MustCompile(`\p{N}|\p{L}[_\-!@#$%^&*+/=~]\S|\p{Ll}\p{Lu}|[!@#$%^&*]\p{L}`)
	// flag is a command's option and its value.
	flag = regexp.MustCompile(`(--?[A-Za-z][\w-]*)[ \t]+("[^"]*"|'[^']*'|[^\s-]\S*)`)
)

// nameEnd is where the first secret's name of line ends, -1 when it names none.
func nameEnd(line []glyph) int {
	text := plainText(line)
	at := -1
	for _, m := range nameWord.FindAllStringIndex(text, -1) {
		if secretName(text[m[0]:m[1]]) {
			at = m[1]
			break
		}
	}
	if m := spacedKey.FindStringIndex(text); m != nil && (at < 0 || m[1] < at) {
		at = m[1]
	}
	if at < 0 {
		return -1
	}
	return len([]rune(text[:at]))
}

// hideNamed hides, on each line that names a secret, what may be its value: all after a ":" or "=", every inline code,
// and after a verb any word that does not read as one.
func hideNamed(text []glyph) []glyph {
	var out []glyph
	for i, line := range splitLines(text) {
		if i > 0 {
			out = append(out, glyph{r: '\n'})
		}
		end := nameEnd(line)
		if end < 0 {
			out = append(out, line...)
			continue
		}
		// A name in inline code may hold its value too, as in `API_KEY=x`, which hideInText saw.
		for end < len(line) && line[end].style.code && line[end-1].style.code && !strings.ContainsRune(":=", line[end].r) {
			end++
		}
		out = append(out, line[:end]...)
		rest := line[end:]
		if at := slices.IndexFunc(rest, func(g glyph) bool { return g.r == ':' || g.r == '=' }); at >= 0 {
			value := plainText(rest[at+1:])
			if hides("secret", value) && !(numeric.MatchString(value) && countName.MatchString(plainText(line[:end]))) {
				joint := rest[:at+1]
				if at > 0 {
					joint = hideWords(joint)
				}
				out = append(append(out, joint...), hiddenAfter(rest[at+1:])...)
				continue
			}
		}
		out = append(out, hideWords(rest)...)
	}
	return out
}

// hiddenAfter stands for text, keeping the space it starts with.
func hiddenAfter(text []glyph) []glyph {
	var out []glyph
	for _, g := range text {
		if !unicode.IsSpace(g.r) {
			break
		}
		out = append(out, g)
	}
	return append(out, styled(redacted, textStyle{veiled: true})...)
}

// hideWords hides every inline code of text and, once a verb came, the words that look like a value.
func hideWords(text []glyph) []glyph {
	var out []glyph
	joined := false
	for start := 0; start < len(text); {
		end := start + 1
		if s := text[start].style; s.code && !s.veiled {
			for end < len(text) && text[end].style == s {
				end++
			}
			out = append(out, styled(redacted, textStyle{veiled: true})...)
			start = end
			continue
		}
		space := unicode.IsSpace(text[start].r)
		for end < len(text) && !text[end].style.code && unicode.IsSpace(text[end].r) == space && text[end].style.veiled == text[start].style.veiled {
			end++
		}
		word := plainText(text[start:end])
		if joined && !text[start].style.veiled && valueLike.MatchString(word) {
			out = append(out, styled(redacted, textStyle{veiled: true})...)
		} else {
			out = append(out, text[start:end]...)
		}
		joined = joined || verb.MatchString(word)
		start = end
	}
	return out
}

// hideNested hides, in a code block, the lines a secret's name opens: a list, a block of text or fields under it.
func hideNested(text []glyph) []glyph {
	var out []glyph
	under := -1
	for i, line := range splitLines(text) {
		if i > 0 {
			out = append(out, glyph{r: '\n'})
		}
		plain := plainText(line)
		trimmed := strings.TrimSpace(plain)
		indent := len(plain) - len(strings.TrimLeft(plain, " "))
		if under >= 0 && trimmed != "" {
			if indent > under || indent == under && strings.HasPrefix(trimmed, "- ") {
				out = append(append(out, line[:indent]...), styled(redacted, textStyle{veiled: true})...)
				continue
			}
			under = -1
		}
		out = append(out, line...)
		if name := nameEnd(line); name >= 0 {
			if rest := strings.TrimSpace(string([]rune(plain)[name:])); rest != "" && strings.Trim(strings.ReplaceAll(rest, redacted, ""), "\"':=|>+-{[( ") == "" {
				under = indent
			}
		}
	}
	return out
}

// hideFlags hides the value of a command's option named like a secret.
func hideFlags(text []glyph) []glyph {
	plain := plainText(text)
	hidden := flag.ReplaceAllStringFunc(plain, func(m string) string {
		parts := flag.FindStringSubmatch(m)
		if !secretName(parts[1]) {
			return m
		}
		return strings.TrimSuffix(m, parts[2]) + redacted
	})
	return restyled(text, hidden)
}

func splitLines(text []glyph) [][]glyph {
	out := [][]glyph{nil}
	for _, g := range text {
		if g.r == '\n' {
			out = append(out, nil)
			continue
		}
		out[len(out)-1] = append(out[len(out)-1], g)
	}
	return out
}

// hideInProse is hideInText for a sentence: what a secret's name comes with is hidden too.
func hideInProse(text string) string {
	return plainText(hideFlags(hideNamed(styled(hideInText(text), textStyle{}))))
}

// tableNamesSecret reports whether a cell of a Markdown table is a secret's name; its value may be in any other cell.
func tableNamesSecret(text string) bool {
	return (tableLine.MatchString(strings.SplitN(text, "\n", 2)[0]) || tableDelimiter.MatchString(text)) && slices.ContainsFunc(strings.FieldsFunc(text, func(r rune) bool { return r == '|' || r == '\n' }), secretName)
}

// restyled sets hidden, what is left of from once its secrets are hidden, in the styles from had.
func restyled(from []glyph, hidden string) []glyph {
	var out []glyph
	plain := []rune(plainText(from))
	if hidden == string(plain) && !strings.Contains(hidden, redacted) {
		return from
	}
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
