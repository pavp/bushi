package capture

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

const refusalWords = "required missing invalid incorrect wrong expired revoked disabled inactive empty blank unknown malformed unsupported unauthorized forbidden denied optional rejected needed mandatory common failed match short long weak closed ended " +
	"requerida requerido obligatoria obligatorio necesaria necesario inválida inválido incorrecta incorrecto errónea erróneo caducada caducado expirada expirado vencida vencido revocada revocado desactivada desactivado corta corto larga largo débil"

var (
	// refusals are the states that turn a secret down, so no value follows them on the next line.
	refusals = wordSet(refusalWords)
	// states say how a secret is, never what it is.
	states = wordSet(refusalWords + " enabled active valid accepted changed updated successfully sent created deleted removed rotated generated refreshed used found different incorrectas incorrectos coincide coinciden " +
		"válida válido cambiada cambiado actualizada actualizado restablecida restablecido correctamente")
	// fillers join states into a sentence, and nouns are what it speaks of. No word here may be a usual password, as
	// admin, user or secret.
	fillers = wordSet("contact not no longer already been be is are was were too allowed set reset present provided must should can cannot may has have at least most more than or and but the a an this that your for of in on with to it from again please needs log sign use between shorter equal contain contains include one uppercase lowercase special mismatch do does expire try will up out " +
		"es ha sido ya muy demasiado debe tener al menos más de la el que y o para por favor vuelve inicia este esta acceder en han")
	nouns = wordSet("access resource request header field action audience string number letter digit symbol code error email link page account name value support new old current same recurso correo código cuenta enlace sesión")
	// others are the names of secrets a sentence may add to the first one.
	others      = wordSet("token tokens password passwords jwt csrf otp cookie cookies credentials session authorization authentication api key keys pin clave claves contraseña contraseñas")
	determiners = wordSet("this the your")
	// brings is a word right before a value: after it only a state is no value.
	brings = wordSet("from to with by as is are was were be been a en de por como es son fue ser será ha not no")
	units  = wordSet("characters chars letters digits seconds minutes hours days attempts caracteres letras dígitos segundos minutos horas días intentos")

	// attribute is a name and its quoted value after "=", as in a WWW-Authenticate header.
	attribute = regexp.MustCompile(`[\w-]+\s*=\s*"[^"]*"`)
	// phrase is two words with only spaces between them, which a list of names or parameters lacks.
	phrase = regexp.MustCompile(`[^\s,;=]+\s+[^\s,;=]+(?:[\s,;]|$)`)
	// encodedPhrase is a run of text with a percent-encoded space.
	encodedPhrase = regexp.MustCompile(`[^\s&"'<>=]*(?:\+|%(?:25)*20)[^\s&"'<>]*`)
	// enclosed is text in quotes or parentheses, closed or not, a value a sentence sets apart; an apostrophe opens none.
	enclosed = regexp.MustCompile("(^|[^\\p{L}\\p{N}])(`[^`]+`|\"[^\"]+\"|“[^”]+”|«[^»]+»|\\([^)]+\\)|\\[[^\\]]+\\]|'[^'\n]+'|(?s:[`\"“«(\\['].+)$)")
	// veilRun is hidden words in a row, drawn as one so that their number does not show.
	veilRun = regexp.MustCompile(redacted + `(?:[ \t]*` + redacted + `)+`)
	// link is a word that comes between a name and what is said of it, a value or a state.
	link = regexp.MustCompile(`(?i)^(?:is|are|was|were|be|must|should|has|have|had|been|to|as|es|son|fue|era|será|se|ha|sido|debe|é|est|ist|[-=]*>|→|[-—–|:=])$`)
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
		if closed := width+len(inside) < len(p[2]); closed && (others[strings.ToLower(inside)] || saysHow(inside, true)) {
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
		end := nameEnd(styled(line, textStyle{}))
		if end >= 0 {
			end = len(string([]rune(line)[:end]))
		}
		// Only a line that turns its secret down leaves no value for the next one.
		leaves := end >= 0 && (leadsIn(line) || !refuses(line[end:]))
		if (awaited || named && (len(words) == 1 || bullet.MatchString(line)) && !others[strings.ToLower(words[0])]) && !saysHow(line, true) {
			lines[i], awaited = redacted, leaves
			continue
		}
		if end < 0 {
			lines[i], awaited = hideWords(line), awaited && !refuses(line)
			continue
		}
		named = true
		start := strings.LastIndexAny(line[:end], " \t") + 1
		name := line[start:end]
		awaited = leaves
		if bare := strings.TrimLeft(name, around); !plainName.MatchString(bare) && spokenName.FindString(bare) != bare && !spacedKey.MatchString(line[:end]) {
			name = hideWords(name)
		}
		before := valueFirst.ReplaceAllStringFunc(line[:start]+"\x00", func(s string) string {
			p := valueFirst.FindStringSubmatch(s)
			if pointing[strings.ToLower(p[2])] || others[strings.ToLower(p[2])] {
				return s
			}
			return p[1] + redacted + p[3]
		})
		lines[i] = hideWords(strings.TrimSuffix(before, "\x00")) + name + hideAfterName(line[end:])
	}
	return veilRun.ReplaceAllString(strings.Join(lines, "\n"), redacted)
}

// refuses reports whether text turns a secret down and says nothing else of it, as "expired" but not "expired, a new one
// was created".
func refuses(text string) bool {
	refused := false
	for _, w := range strings.Fields(strings.ToLower(text)) {
		w = strings.Trim(w, around)
		if states[w] && !refusals[w] {
			return false
		}
		refused = refused || refusals[w]
	}
	return refused
}

// around is what may stand around a word.
const around = ".,;:!?\"'`()[]“”«»*"

// hideWords hides the words of a line that look like a value.
func hideWords(line string) string {
	return plainText(hideValues(hideFlags(restyled(styled(line, textStyle{}), line))))
}

// hideAfterName hides each clause after a secret's name but those that only say how the secret is. What leads to a value
// has no complete list, so anything else counts as one.
func hideAfterName(text string) string {
	var out strings.Builder
	for first := true; text != ""; first = false {
		end := clauseEnd(text)
		clause := text[:end]
		text = text[end:]
		said := strings.TrimLeft(clause, " \t")
		linked := !first
		for {
			word, _, more := strings.Cut(said, " ")
			if !more || !link.MatchString(word) {
				break
			}
			said, linked = strings.TrimLeft(said[len(word):], " \t"), true
		}
		if strings.Trim(said, around+" \t") == "" || saysHow(said, linked) {
			out.WriteString(clause)
			continue
		}
		lead := clause[:len(clause)-len(said)]
		if lead == "" {
			lead = " "
		}
		out.WriteString(lead + redacted)
	}
	return out.String()
}

// saysHow reports whether clause tells only the state of a secret or a limit on it, as "too short" or "at least 8
// characters". When linked, as after "is", it starts where a value may stand.
func saysHow(clause string, linked bool) bool {
	words := strings.Fields(strings.ToLower(clause))
	for i, w := range words {
		words[i] = strings.Trim(w, around)
	}
	counted := func(i int) bool {
		return i+1 < len(words) && smallCount.MatchString(words[i]) && units[words[i+1]]
	}
	for i, w := range words {
		last := i == len(words)-1
		brought := i == 0 && linked || i > 0 && brings[words[i-1]]
		if i > 0 && words[i-1] == "a" && (i == 1 && linked || i > 1 && (brings[words[i-2]] || fillers[words[i-2]])) {
			// The English article, as in "must be a string", and not the Spanish "to".
			brought = false
		}
		// What a new sentence speaks of, as in "failed: token has expired".
		subject := i == 0 && !last && link.MatchString(words[1])
		// A verb, as in "to access this resource".
		subject = subject || w == "access" && !last && determiners[words[i+1]]
		switch {
		case w == "" || w == redacted || states[w] || units[w]:
		// A range, as "8 and 64 characters", names its unit once.
		case counted(i) || smallCount.MatchString(w) && !last && fillers[words[i+1]] && counted(i+2):
		case fillers[w] && !(brought && last):
		case nouns[w] && (!brought || subject):
		// Another secret's name is one only as what the sentence goes on to speak of.
		case others[w] && (!brought && (!last || i > 0) || subject):
		default:
			return false
		}
	}
	return true
}

// clauseEnd is where the clause text starts with ends.
func clauseEnd(text string) int {
	for i, r := range text {
		if strings.ContainsRune(".,;:!?", r) && (i+1 == len(text) || text[i+1] == ' ') {
			return i + 1
		}
	}
	return len(text)
}
