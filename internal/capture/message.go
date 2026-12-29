package capture

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	// states say how a secret is, never what it is.
	states = wordSet("required missing invalid incorrect wrong expired revoked disabled enabled active inactive valid empty blank unknown malformed unsupported unauthorized forbidden denied optional accepted rejected changed updated needed mandatory common successfully short long weak closed ended " +
		"requerida requerido obligatoria obligatorio necesaria necesario inválida inválido incorrecta incorrecto errónea erróneo caducada caducado expirada expirado vencida vencido revocada revocado válida válido desactivada desactivado corta corto larga largo débil cambiada cambiado actualizada actualizado restablecida restablecido correctamente")
	// fillers join states into a sentence; one alone may be the secret.
	fillers = wordSet("not no longer already been be is are was were too allowed set reset present provided found match must should can cannot may has have at least most more than or and but the a an this that your for of in on with to it from again please needs log sign access use resource request header field action audience between longer shorter equal string number contain contains include one uppercase lowercase letter digit symbol special " +
		"es ha sido ya muy demasiado debe tener al menos más de la el que y o para por favor vuelve inicia sesión este esta recurso acceder en")
	units = wordSet("characters chars letters digits seconds minutes hours days attempts caracteres letras dígitos segundos minutos horas días intentos")

	// attribute is a quoted value after "=", as in a WWW-Authenticate header.
	attribute = regexp.MustCompile(`=\s*"[^"]*"`)
	// phrase is two words with only spaces between them, which a list of names or parameters lacks.
	phrase = regexp.MustCompile(`[^\s,;=]+\s+[^\s,;=]+(?:[\s,;]|$)`)
	// encodedPhrase is a run of text with a percent-encoded space.
	encodedPhrase = regexp.MustCompile(`[^\s&"'<>=]*(?:\+|%(?:25)*20)[^\s&"'<>]*`)
	// enclosed is text in quotes or parentheses, closed or not, a value a sentence sets apart; an apostrophe opens none.
	enclosed = regexp.MustCompile("(^|[^\\p{L}\\p{N}])(`[^`]+`|\"[^\"]+\"|“[^”]+”|«[^»]+»|\\([^)]+\\)|\\[[^\\]]+\\]|'[^'\n]+'|(?s:[`\"“«(\\['].+)$)")
	// veilRun is hidden words in a row, drawn as one so that their number does not show.
	veilRun = regexp.MustCompile(redacted + `(?:[ \t]*` + redacted + `)+`)
	// joining ties a secret's name to what follows it as ":" does.
	joining = regexp.MustCompile(`(?i)[-=]*>|→|\s[-—–|](?:\s|$)|\s(?:é|est|ist|fue|sea|sería|queda|quedó|became|becomes|equals)\s`)
	// preposition brings a secret's new or old value, whatever the verb: "changed from", "fijada en", "cambió la clave a".
	// "a" counts only after a, o or ó, as Spanish verbs and names end, since in English it is an article.
	preposition = regexp.MustCompile(`(?i)\s(?:from|with|by|en|por|como)\s|(?:^|[aoó])\s+a\s|(?:[ai]d[ao]|ó)\s+de\s`)
	// valueFirst is a sentence that gives the value before the name, as "x is your password".
	valueFirst = regexp.MustCompile(`(?i)(^\s*|[.!:,;]\s+)(\S+)(\s+(?:is|was|es|fue|será)\s+(?:now\s+)?(?:your|the|my|tu|su|mi|la|el)\s)`)
	pointing   = wordSet("this that it here what which esta este esto cuál")
	bullet     = regexp.MustCompile(`^\s*(?:[-*•]|\d+[.)])\s+`)
)

// hideInMessage hides what the sentences of text tell of a secret, once hideInText or hideInJSON hid its pairs. A
// sentence that only says how the secret is, as "the token is expired", stays.
func hideInMessage(text string) string {
	var out strings.Builder
	rest := 0
	for i := 0; i < len(text); i++ {
		if text[i] != '{' && text[i] != '[' && (text[i] != '"' || strings.TrimSpace(text[:i]) != "") {
			continue
		}
		var raw json.RawMessage
		if json.NewDecoder(strings.NewReader(text[i:])).Decode(&raw) != nil || !bytes.ContainsRune(raw, '"') {
			continue
		}
		before := text[rest:i]
		out.WriteString(hideInSentences(before))
		if nameEnd(styled(before, textStyle{})) >= 0 && leadsIn(before) {
			out.WriteString(redacted)
		} else {
			out.WriteString(jsonTokens.ReplaceAllStringFunc(string(raw), func(token string) string {
				if token[0] != '"' {
					return token
				}
				return hideInString(token, hideInMessage)
			}))
		}
		rest = i + len(raw)
		i = rest - 1
	}
	return out.String() + hideInSentences(text[rest:])
}

func hideInSentences(text string) string {
	text = encodedPhrase.ReplaceAllStringFunc(text, func(run string) string {
		if plain := decoded(run); plain != run && hideInMessage(plain) != plain {
			return redacted
		}
		return run
	})
	var out strings.Builder
	rest := 0
	for _, m := range attribute.FindAllStringIndex(text, -1) {
		quoted := m[0] + strings.IndexByte(text[m[0]:], '"') + 1
		out.WriteString(hideInSentence(text[rest:m[0]]) + text[m[0]:quoted] + hideInSentence(text[quoted:m[1]-1]))
		rest = m[1] - 1
	}
	return out.String() + hideInSentence(text[rest:])
}

func hideInSentence(text string) string {
	if nameEnd(styled(text, textStyle{})) < 0 || !phrase.MatchString(text) {
		return text
	}
	text = enclosed.ReplaceAllStringFunc(text, func(m string) string {
		p := enclosed.FindStringSubmatch(m)
		_, width := utf8.DecodeRuneInString(p[2])
		inside := strings.TrimRight(p[2][width:], "`\"”»)]'")
		if plainName.MatchString(inside) || saysHow(inside) {
			return m
		}
		return p[1] + p[2][:width] + redacted + p[2][width+len(inside):]
	})
	named, awaited := false, false
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		if (awaited || named && (len(words) == 1 || bullet.MatchString(line)) && !plainName.MatchString(words[0])) && !saysHow(line) {
			lines[i], awaited = redacted, false
			continue
		}
		end := nameEnd(styled(line, textStyle{}))
		if awaited = end >= 0; !awaited {
			continue
		}
		named = true
		end = len(string([]rune(line)[:end]))
		// A name near the end of its line leaves its value for the next one.
		after := strings.Fields(line[end:])
		awaited = len(after) == 0 || len(after) <= 4 && !saysHow(line[end:])
		m := joining.FindStringIndex(line[end:])
		if p := preposition.FindStringIndex(line[end:]); p != nil && (m == nil || p[0] < m[0]) {
			m = p
		}
		if m != nil {
			if to := end + m[1]; !saysHow(line[to:]) {
				lines[i] = strings.TrimRight(line[:to], " ") + " " + redacted
			}
		}
		lines[i] = valueFirst.ReplaceAllStringFunc(lines[i], func(s string) string {
			p := valueFirst.FindStringSubmatch(s)
			if pointing[strings.ToLower(p[2])] || plainName.MatchString(p[2]) {
				return s
			}
			return p[1] + redacted + p[3]
		})
	}
	text = strings.Join(lines, "\n")
	return veilRun.ReplaceAllString(plainText(hideValues(hideFlags(restyled(styled(text, textStyle{}), text)), true)), redacted)
}

// saysHow reports whether clause tells only the state of a secret or a limit on it, as "too short" or "at least 8
// characters".
func saysHow(clause string) bool {
	words := strings.Fields(strings.ToLower(clause))
	for i, w := range words {
		words[i] = strings.TrimRight(w, ".,;:!?")
	}
	counted := func(i int) bool {
		return i+1 < len(words) && smallCount.MatchString(words[i]) && units[words[i+1]]
	}
	for i, w := range words {
		// A range, as "8 and 64 characters", names its unit once.
		counts := counted(i) || smallCount.MatchString(w) && i+1 < len(words) && fillers[words[i+1]] && counted(i+2)
		if !states[w] && !units[w] && !counts && (!fillers[w] || len(words) == 1) {
			return false
		}
	}
	return true
}

// clauseEnd is where the clause line starts with ends.
func clauseEnd(line []glyph) int {
	for i, g := range line {
		if strings.ContainsRune(".,;:!?", g.r) && (i+1 == len(line) || line[i+1].r == ' ') {
			return i + 1
		}
	}
	return len(line)
}
