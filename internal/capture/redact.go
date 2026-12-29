package capture

import (
	"bytes"
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// redacted stands for a hidden secret; the bushi-evidence skill uses the same mark.
const redacted = "‹redacted›"

// marked is a value whose own marks tell where it ends.
const marked = `\\+"[^\n]*|"(?:[^"\\]|\\.)*"?|'[^'\n]*(?:'\w[^'\n]*)*'?|(?s:[\[{].*)`

// besideClave are the words that make "clave" after them mean key, as in "palabra clave" or "es clave".
const besideClave = `palabras?|puntos?|factor(?:es)?|papel(?:es)?|piezas?|datos?|conceptos?|elementos?|momentos?|ideas?|aspectos?|temas?|personas?|fechas?|pasos?|decisi[oó]n(?:es)?|partes?|archivos?|es|son|fue|era|muy`

var (
	// secretParts tell a secret's name wherever they are in it, its separators aside.
	secretParts = regexp.MustCompile(`password|passwd|passphrase|passcode|pwd|secret|token|cookie|authorization|bearer|credential|csrf|xsrf|signature|(api|access|auth|private|signing|session)key|sessionid|contrase(n|u00f1)?a|pincode`)
	// secretWords tell one only as a whole word: author, compass and design hold them too.
	secretWords = []string{"pass", "auth", "otp", "jwt", "sid", "sig", "session", "clave", "claves", "pin", "pins"}
	wordStart   = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	notWord     = regexp.MustCompile(`[^a-z0-9]+`)
	unaccented  = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ñ", "n", "\u0301", "", "\u0303", "")
	// otherSense is a "clave" that means key and a "pin" that means to fix or a mark, which name no secret.
	otherSense = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:(?:` + besideClave + `)[ _-]claves?|(?:map|gpio)[ _-]pins?` +
		`|claves?[ _/-](?:primarias?|for[aá]neas?|ajenas?|p[uú]blicas?|candidatas?|compuestas?|valor(?:es)?|(?:de[ _-])?(?:partici[oó]n|orden(?:aci[oó]n)?|cach[eé]|b[uú]squeda|traducci[oó]n|idioma)|del [eé]xito|es que)` +
		`)(?:$|[^\p{L}\p{N}])` +
		// Only a "pin" where a verb stands, never "PIN": "we sent you PIN 1" and "your pin the team chose" name one.
		`|(?:^|[\n.;!?]\s*|\b(?:we|to|should|must|can|will|always|please) )(?-i:[Pp]in) (?:the|all|every|each|versions?|dependenc(?:y|ies))\b|\b(?:we|always) (?-i:pin) [a-z]`)
	pinVerb    = regexp.MustCompile(`[Pp]in [a-z]`)
	givesValue = regexp.MustCompile(`(?i)[:=→(]|\s[-—–]+>?\s|\s(?:is|was|es|fue|será|will be)\s`)
	// countName is a name like max_tokens, whose number says how many and hides nothing.
	countName  = regexp.MustCompile(`(?i)tokens|token_?(count|limit)|expires`)
	numeric    = regexp.MustCompile(`^\s*-?[\d.]+\s*$`)
	jsonTokens = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|[{}\[\],:]|\s+|[^\s{}\[\],:"]+`)

	jwt = regexp.MustCompile(`eyJ[\w-]+\.eyJ[\w-]+\.[\w-]*`)
	// userinfo is the user and password a URL carries before its host.
	userinfo = regexp.MustCompile(`//[^/\s"'<>]*@`)
	// encodedPair is a run of text that carries "=" or ":" percent-encoded, so it may hold a pair.
	encodedPair = regexp.MustCompile(`[^\s&"'<>=]*%(?:25)*3[DdAa][^\s&"'<>]*`)
	// markup is the start of an HTML or XML tag.
	markup = regexp.MustCompile(`<[/!?]?[A-Za-z]`)
	word   = regexp.MustCompile(`[\w.%\\\[\]\-ñÑ\x{303}]+`)
	// spacedKey is a name written as two words, as in "API key".
	spacedKey = regexp.MustCompile(`(?i)(?:api|access|auth|private|signing|session)\s+key`)
	// pair is a name, what joins it to its value, and the value: quoted, a list or object cut short, up to the next
	// parameter after "=", or the rest of the line after ":".
	pair  = regexp.MustCompile(`((?:(?i:api|access|auth|private|secret|signing|session) |\b(?i:` + besideClave + `|map|gpio)[ _-])?(?:[\w.\-\[\]%$ñÑ\x{303}]|\\u00[fF]1)+)(?:(\\*["']?\s*=\s*)(` + marked + `|[^>&\n][^&\n]*)|(\\*["']?\s*(?:=>|:)\s*)(` + marked + `|[^\n]+))`)
	quote = regexp.MustCompile(`^\\*["']`)
)

// decoded undoes percent-encoding, also when it was applied more than once.
func decoded(text string) string {
	for range 3 {
		next, err := url.QueryUnescape(text)
		if err != nil || next == text {
			break
		}
		text = next
	}
	return text
}

// secretName reports whether a field, parameter or header called name holds a secret.
func secretName(name string) bool {
	words := notWord.Split(unaccented.Replace(strings.ToLower(withoutOtherSenses(wordStart.ReplaceAllString(decoded(name), "$1 $2")))), -1)
	return secretParts.MatchString(strings.Join(words, "")) ||
		slices.ContainsFunc(words, func(w string) bool { return slices.Contains(secretWords, w) })
}

// withoutOtherSenses blanks the words of text that look like a secret's name and are none, each byte with a space.
func withoutOtherSenses(text string) string {
	out := []byte(text)
	for _, m := range otherSense.FindAllStringIndex(text, -1) {
		line, _, _ := strings.Cut(text[m[1]:], "\n")
		// "Pin the version" fixes it; "pin the team chose is 1" gives one.
		if pinVerb.MatchString(text[m[0]:m[1]]) && givesValue.MatchString(line) {
			continue
		}
		copy(out[m[0]:m[1]], strings.Repeat(" ", m[1]-m[0]))
	}
	return string(out)
}

// hides reports whether the value of name is to be hidden; yes, no, nothing and a count reveal no secret.
func hides(name, value string) bool {
	switch strings.TrimSpace(value) {
	case "", "true", "false", "null":
		return false
	}
	return secretName(name) && !(numeric.MatchString(value) && countName.MatchString(name))
}

// following stands for what comes after a text, to learn whether a secret runs on into it.
const following = "\x00"

// runsOn reports whether the value of a secret is still open at the end of text.
func runsOn(text string) bool {
	return !strings.HasSuffix(hideInPairs(text+following), following)
}

// hideInText hides the secrets any text carries: in JSON inside it, in markup, in URLs and in pairs of a name and a
// value. Outside JSON a value ends with its line; markup that names a secret is hidden whole, since a tag, its attributes
// and what it holds can place the value anywhere.
func hideInText(text string) string {
	if markup.MatchString(text) && namedInMarkup(text) {
		return redacted
	}
	var out strings.Builder
	rest := 0
	for i := 0; i < len(text); i++ {
		if text[i] != '{' && text[i] != '[' {
			continue
		}
		var raw json.RawMessage
		// A list with no text, as the index in a[0], is no document.
		if json.NewDecoder(strings.NewReader(text[i:])).Decode(&raw) != nil || !bytes.ContainsRune(raw, '"') {
			continue
		}
		before := text[rest:i]
		out.WriteString(hideInPlain(before))
		if runsOn(before) {
			out.WriteString(redacted)
			rest = len(text)
			if end := strings.IndexByte(text[i+len(raw):], '\n'); end >= 0 {
				rest = i + len(raw) + end
			}
		} else {
			out.WriteString(hideInJSON(string(raw)))
			rest = i + len(raw)
		}
		i = rest - 1
	}
	return out.String() + hideInPlain(text[rest:])
}

// namedInMarkup reports whether any word of text, a tag or an attribute included, is a secret's name.
func namedInMarkup(text string) bool {
	text = withoutOtherSenses(html.UnescapeString(text))
	return spacedKey.MatchString(text) || slices.ContainsFunc(word.FindAllString(text, -1), secretName)
}

// hideInJSON hides the secrets of a valid JSON document and leaves the rest as it was written.
func hideInJSON(doc string) string {
	type container struct{ object, secret, named bool }
	var (
		out   strings.Builder
		open  []container
		name  string
		isKey bool
		at    int
	)
	for _, token := range jsonTokens.FindAllString(doc, -1) {
		in, start := container{}, at
		at += len(token)
		if len(open) > 0 {
			in = open[len(open)-1]
		}
		switch first := token[0]; {
		case first == '{' || first == '[':
			open = append(open, container{object: first == '{', secret: in.secret || secretName(name) || in.named && strings.EqualFold(name, "value"), named: first == '{' && namesSecret(doc[start:])})
			name, isKey = "", first == '{'
		case first == '}' || first == ']':
			open, name, isKey = open[:len(open)-1], "", false
		case first == ',':
			name, isKey = "", in.object
		case first == ':' || strings.TrimSpace(token) == "":
		case isKey:
			json.Unmarshal([]byte(token), &name)
			token, isKey = hideInString(token, hideInText), false
		case hides(name, strings.Trim(token, `"`)) ||
			(in.secret || in.named && strings.EqualFold(name, "value")) && hides("secret", strings.Trim(token, `"`)):
			token = `"` + redacted + `"`
		case first == '"':
			token = hideInString(token, hideInText)
		}
		out.WriteString(token)
	}
	return out.String()
}

// namesSecret reports whether the object doc starts with gives a secret's name as data, beside its value.
func namesSecret(doc string) bool {
	var fields struct{ Name, Key any }
	json.NewDecoder(strings.NewReader(doc)).Decode(&fields)
	name, _ := fields.Name.(string)
	key, _ := fields.Key.(string)
	return secretName(name) || secretName(key)
}

// hideInString hides with hide the secrets inside a JSON string, written again only when it holds one.
func hideInString(quoted string, hide func(string) string) string {
	var text string
	if json.Unmarshal([]byte(quoted), &text) != nil {
		return quoted
	}
	hidden := hide(text)
	if hidden == text {
		return quoted
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(hidden)
	return strings.TrimSuffix(b.String(), "\n")
}

// hideInPlain hides the secrets of text that holds no JSON document.
func hideInPlain(text string) string {
	text = jwt.ReplaceAllString(text, redacted)
	text = userinfo.ReplaceAllString(text, "//"+redacted+"@")
	text = encodedPair.ReplaceAllStringFunc(text, func(run string) string {
		if plain := decoded(run); plain != run && hideInText(plain) != plain {
			return redacted
		}
		return run
	})
	return hideInPairs(text)
}

func hideInPairs(text string) string {
	return pair.ReplaceAllStringFunc(text, func(p string) string {
		m := pair.FindStringSubmatch(p)
		name, joint, value := m[1], m[2]+m[4], m[3]+m[5]
		mark := quote.FindString(value)
		if !hides(name, value) {
			// A closed quote ends whatever is inside it.
			if inside, ok := strings.CutSuffix(value[len(mark):], mark); ok && mark != "" {
				return name + joint + mark + hideInPairs(inside) + mark
			}
			return name + joint + hideInPairs(value)
		}
		return name + joint + mark + redacted + mark
	})
}

var cookieValue = regexp.MustCompile(`=[^;]*`)

// hideInHeader hides the secrets of one header line; a cookie keeps its name and attributes.
func hideInHeader(line string) string {
	name, value, _ := strings.Cut(line, ":")
	if strings.EqualFold(name, "set-cookie") {
		first := cookieValue.FindStringIndex(value)
		if first == nil {
			return name + ": " + redacted
		}
		return name + ":" + value[:first[0]] + "=" + redacted + value[first[1]:]
	}
	if hides(name, value) {
		return name + ": " + redacted
	}
	return name + ":" + hideInMessage(hideInText(value))
}
