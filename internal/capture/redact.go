package capture

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// redacted stands for a hidden secret; the bushi-evidence skill uses the same mark.
const redacted = "‹redacted›"

// marked is a value whose own marks tell where it ends.
const marked = `\\+"[^\n]*|"(?:[^"\\]|\\.)*"?|'[^'\n]*(?:'\w[^'\n]*)*'?|(?s:[\[{].*)`

var (
	// secretParts tell a secret's name wherever they are in it, its separators aside.
	secretParts = regexp.MustCompile(`password|passwd|passphrase|passcode|pwd|secret|token|cookie|authorization|bearer|credential|csrf|xsrf|signature|(api|access|auth|private|signing|session)key|sessionid`)
	// secretWords tell one only as a whole word: author, compass and design hold them too.
	secretWords = []string{"pass", "auth", "otp", "jwt", "sid", "sig", "session"}
	wordStart   = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	notWord     = regexp.MustCompile(`[^a-z0-9]+`)
	// countName is a name like max_tokens, whose number says how many and hides nothing.
	countName  = regexp.MustCompile(`(?i)tokens|token_?(count|limit)|expires`)
	numeric    = regexp.MustCompile(`^\s*-?[\d.]+\s*$`)
	jsonTokens = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|[{}\[\],:]|\s+|[^\s{}\[\],:"]+`)

	jwt = regexp.MustCompile(`eyJ[\w-]+\.eyJ[\w-]+\.[\w-]*`)
	// userinfo is the user and password a URL carries before its host.
	userinfo = regexp.MustCompile(`//[^/\s"'<>]*@`)
	// encodedPair is a run of text that carries "=" or ":" percent-encoded, so it may hold a pair.
	encodedPair = regexp.MustCompile(`[^\s&"'<>=]*%(?:25)*3[DdAa][^\s&"'<>]*`)
	tag         = regexp.MustCompile(`<([\w:.-]+)[^<>]*>`)
	tagName     = regexp.MustCompile(`\s(?:name|id|property|key)\s*=\s*["']?([^\s"'>]+)`)
	tagValue    = regexp.MustCompile(`(\s(?:value|content)\s*=\s*)("[^"]*"|'[^']*'|[^\s>]+)`)
	// pair is a name, what joins it to its value, and the value: quoted, a list or object cut short, up to the next
	// parameter after "=", or the rest of the line after ":".
	pair  = regexp.MustCompile(`((?:(?i:api|access|auth|private|secret|signing|session) )?[\w.\-\[\]%$]+)(?:(\\*["']?\s*=\s*)(` + marked + `|[^>&\n][^&\n]*)|(\\*["']?\s*(?:=>|:)\s*)(` + marked + `|[^\n]+))`)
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
	words := notWord.Split(strings.ToLower(wordStart.ReplaceAllString(decoded(name), "$1 $2")), -1)
	return secretParts.MatchString(strings.Join(words, "")) ||
		slices.ContainsFunc(words, func(w string) bool { return slices.Contains(secretWords, w) })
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
// value. Outside JSON a value ends with its line.
func hideInText(text string) string {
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
		} else {
			out.WriteString(hideInJSON(string(raw)))
		}
		rest = i + len(raw)
		i = rest - 1
	}
	return out.String() + hideInPlain(text[rest:])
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
			open = append(open, container{object: first == '{', secret: in.secret || secretName(name), named: first == '{' && namesSecret(doc[start:])})
			name, isKey = "", first == '{'
		case first == '}' || first == ']':
			open, name, isKey = open[:len(open)-1], "", false
		case first == ',':
			name, isKey = "", in.object
		case first == ':' || strings.TrimSpace(token) == "":
		case isKey:
			json.Unmarshal([]byte(token), &name)
			token, isKey = hideInString(token), false
		case hides(name, strings.Trim(token, `"`)) ||
			(in.secret || in.named && strings.EqualFold(name, "value")) && hides("secret", strings.Trim(token, `"`)):
			token = `"` + redacted + `"`
		case first == '"':
			token = hideInString(token)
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

// hideInString hides the secrets inside a JSON string, written again only when it holds one.
func hideInString(quoted string) string {
	var text string
	if json.Unmarshal([]byte(quoted), &text) != nil {
		return quoted
	}
	hidden := hideInText(text)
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
	if strings.HasPrefix(strings.TrimSpace(text), "<") {
		return hideInMarkup(text, hideInPairs)
	}
	return hideInPairs(hideInMarkup(text, func(s string) string { return s }))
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

// hideInMarkup hides what an element named like a secret holds, by its tag or by an attribute, and that attribute's
// value; the text and the tags around go through hide one by one.
func hideInMarkup(text string, hide func(string) string) string {
	var out strings.Builder
	for {
		m := tag.FindStringSubmatchIndex(text)
		if m == nil {
			return out.String() + hide(text)
		}
		before, element, name, rest := text[:m[0]], text[m[0]:m[1]], text[m[2]:m[3]], text[m[1]:]
		field := tagName.FindStringSubmatch(element)
		named := field != nil && secretName(field[1])
		if named {
			element = tagValue.ReplaceAllString(element, `$1"`+redacted+`"`)
		}
		out.WriteString(hide(before) + hide(element))
		closed := !strings.HasSuffix(element, "/>")
		if end := closing(rest, name); closed && (secretName(name) || named && end < len(rest) || runsOn(before)) {
			out.WriteString(redacted)
			rest = rest[end:]
		}
		text = rest
	}
}

// closing is where the closing tag of an open element called name starts in text, its end when there is none.
func closing(text, name string) int {
	depth := 1
	for _, m := range regexp.MustCompile(`<(/?)`+regexp.QuoteMeta(name)+`[\s/>]`).FindAllStringSubmatchIndex(text, -1) {
		if m[2] == m[3] {
			depth++
		} else if depth--; depth == 0 {
			return m[0]
		}
	}
	return len(text)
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
	return name + ":" + hideInText(value)
}
