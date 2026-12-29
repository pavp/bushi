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

// parseAnswer reads an answer's Markdown, its secrets still in it; Markdown it does not know stays as written.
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
	return out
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

var (
	nameWord = regexp.MustCompile(`[\p{L}\p{N}_.\-]+`)
	// spokenName is a secret's name in other languages a session may use.
	spokenName = regexp.MustCompile(`(?i)contrase(?:ñ|n\x{303}?)a|credencial|senha|mot de passe|passwort|kennwort`)
	// countWord is a name that counts tokens and holds none.
	countWord = regexp.MustCompile(`(?i)^max_?tokens$|^token_?(count|limit)$`)
	// plainName is a secret's name and nothing else: a word that only contains one, as supersecret, may be the value.
	plainName = regexp.MustCompile(`(?i)^((api|access|auth|private|secret|admin|user|db|client|refresh|bearer|login|session|csrf|jwt|otp|keys?|tokens?|passwords?|passwd|pwd|passphrases?|passcodes?|credentials?|cookies?|secrets?|authorization|authentication|contrase(?:ñ|n\x{303}?)as?|claves?|pins?)(_|$))+$`)
	verb      = regexp.MustCompile(`(?i)^(is|are|was|were|be|es|son|era|será|to|as)$`)
	// valueLike is a word no sentence has: digits past a small count, a symbol or a capital inside it, or all capitals.
	valueLike  = regexp.MustCompile(`\p{N}|\p{L}[._\-!@#$%^&*+/=~]\S|\p{Ll}\p{Lu}|[!@#$%^&*]\p{L}|\p{Lu}{4,}`)
	smallCount = regexp.MustCompile(`^[(]?\d{1,3}[.,;:)%]*$`)
	flag       = regexp.MustCompile(`(--?[A-Za-z][\w-]*)[ \t]+("[^"]*"|'[^']*'|[^\s-]\S*)`)
)

// nameEnd is where the first secret's name of line ends, -1 when it names none.
func nameEnd(line []glyph) int {
	text := plainText(line)
	names := withoutOtherSenses(text)
	at := -1
	first := func(m []int) {
		if m != nil && (at < 0 || m[1] < at) {
			at = m[1]
		}
	}
	for _, m := range nameWord.FindAllStringIndex(names, -1) {
		if name := names[m[0]:m[1]]; secretName(name) && !countWord.MatchString(name) {
			first(m)
			break
		}
	}
	first(spacedKey.FindStringIndex(text))
	first(spokenName.FindStringIndex(text))
	if at < 0 {
		return -1
	}
	return len([]rune(text[:at]))
}

func namesSecretIn(ps []passage) bool {
	return slices.ContainsFunc(ps, func(p passage) bool {
		cells := func(r rune) bool { return r == '|' || r == '\n' }
		// A path such as /prod/api/key names one only as a whole cell.
		return nameEnd(p.text) >= 0 || p.block && slices.ContainsFunc(strings.FieldsFunc(p.plain(), cells), func(c string) bool {
			return secretName(c) && !countWord.MatchString(strings.TrimSpace(c))
		})
	})
}

// hidePassages hides the secrets of a conversation. Where a value stands beside its name has no rule in prose, so when
// named, because any part of the conversation names a secret, every code block, inline code and word that looks like a
// value is hidden, wherever it is.
func hidePassages(ps []passage, named bool) []passage {
	waiting, started := false, false
	for i, p := range ps {
		text := p.plain()
		p.text = hideFlags(restyled(p.text, hideInText(text)))
		switch {
		case !named:
		case p.block:
			p.text = restyled(p.text, redacted)
			started = true
		case p.heading:
			waiting = false
			p.text = hideValues(p.text, false)
		case waiting && (!started || p.marker != "" || len(strings.Fields(text)) == 1):
			p.text = restyled(p.text, redacted)
			started = true
		default:
			waiting = waiting && strings.HasSuffix(strings.TrimSpace(text), ":")
			p.text = hideValues(p.text, false)
		}
		if named && nameEnd(ps[i].text) >= 0 && (p.heading || awaitsValue(text)) {
			waiting, started = true, false
		}
		ps[i] = p
	}
	return ps
}

// awaitsValue reports whether text, which names a secret, leaves its value for what comes next: it is as short as a
// title, or ends as a lead-in does.
func awaitsValue(text string) bool {
	return len(strings.Fields(text[strings.LastIndexByte(text, '\n')+1:])) <= 3 || leadsIn(text)
}

// leadsIn reports whether text ends as what comes before a value does.
func leadsIn(text string) bool {
	words := strings.Fields(text)
	return len(words) > 0 && (strings.ContainsAny(words[len(words)-1], ":=") || verb.MatchString(words[len(words)-1]))
}

// hideValues hides all that may be a value: after a name's ":" or "=", all after its verb, the line after a name that awaits
// one, and anywhere inline code and words that look like one. When lenient, a clause that only says how the secret is stays.
func hideValues(text []glyph, lenient bool) []glyph {
	var out []glyph
	veil := styled(redacted, textStyle{veiled: true})
	awaited := false
	for i, line := range splitLines(text) {
		if i > 0 {
			out = append(out, glyph{r: '\n'})
		}
		if awaited && len(line) > 0 {
			out, awaited = append(out, veil...), false
			continue
		}
		end := nameEnd(line)
		if end >= 0 {
			awaited = awaitsValue(plainText(line)) && !(lenient && end < len(line) && saysHow(plainText(line[end:])))
			if at := slices.IndexFunc(line[end:], func(g glyph) bool { return g.r == ':' || g.r == '=' }); at >= 0 {
				if value := plainText(line[end+at+1:]); hides("secret", value) && !(lenient && saysHow(value)) {
					lead := value[:len(value)-len(strings.TrimLeft(value, " "))]
					line = append(line[:end+at+1:end+at+1], append(styled(lead, textStyle{}), veil...)...)
				}
			}
		}
		next, clause, how := false, 0, false
		for start := 0; start < len(line); {
			stop := start + 1
			style, space := line[start].style, unicode.IsSpace(line[start].r)
			for stop < len(line) && line[stop].style.code == style.code && line[stop].style.veiled == style.veiled &&
				(style.code || style.veiled || unicode.IsSpace(line[stop].r) == space) {
				stop++
			}
			part := plainText(line[start:stop])
			bare := strings.TrimLeft(strings.TrimRight(part, ".,;:=)"), "-")
			if lenient {
				// hideInSentence already hid what quotes and parentheses hold when it may be a value.
				bare = strings.Trim(bare, "\"'`()“”«»")
			}
			isName := plainName.MatchString(bare)
			if lenient && next && start >= clause && !space {
				clause = start + clauseEnd(line[start:])
				how = saysHow(plainText(line[start:clause]))
			}
			limit := lenient && smallCount.MatchString(part) && saysHow(plainText(line[start:start+clauseEnd(line[start:])]))
			switch {
			case how && start < clause, limit:
				out = append(out, line[start:stop]...)
			case style.veiled || space && !style.code || isName && !next:
				out = append(out, line[start:stop]...)
			case next || style.code || secretName(bare) && !countWord.MatchString(bare) || valueLike.MatchString(part) && (end >= 0 && start >= end || !smallCount.MatchString(part)):
				out = append(out, veil...)
			default:
				out = append(out, line[start:stop]...)
			}
			next = next || end >= 0 && start >= end && verb.MatchString(part)
			start = stop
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
	hidden := hideFlags(restyled(styled(text, textStyle{}), hideInText(text)))
	if nameEnd(hidden) >= 0 {
		hidden = hideValues(hidden, false)
	}
	return plainText(hidden)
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
