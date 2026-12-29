package capture

import (
	"regexp"
	"strings"
)

// redacted stands for a hidden secret; the bushi-evidence skill uses the same mark.
const redacted = "‹redacted›"

var (
	secretWords = regexp.MustCompile(`password|passwd|secret|token|cookie|authorization|apikey|privatekey|credential|sessionid|signature|^(auth|jwt|otp|pwd|sid|sig)$`)
	// countName is a name like max_tokens or token_count, whose number says how many and hides nothing.
	countName  = regexp.MustCompile(`(?i)tokens|token_?(count|limit)|expires`)
	separators = strings.NewReplacer("-", "", "_", "", ".", "", `"`, "")
	// pair is a name and its value in a query string or a form body.
	pair = regexp.MustCompile(`([\w.\-\[\]]+)=([^&\s"'<>;#\\]+)`)
	// jwt is a signed token, recognized by its shape wherever it is.
	jwt         = regexp.MustCompile(`eyJ[\w-]+\.eyJ[\w-]+\.[\w-]*`)
	cookieValue = regexp.MustCompile(`=[^;]*`)
)

// secretName reports whether a field, parameter or header called name holds a secret.
func secretName(name string) bool {
	return secretWords.MatchString(separators.Replace(strings.ToLower(name)))
}

// hideInText hides the secrets that a query string, a form body or any other text carries.
func hideInText(text string) string {
	text = jwt.ReplaceAllString(text, redacted)
	return pair.ReplaceAllStringFunc(text, func(p string) string {
		if name, _, _ := strings.Cut(p, "="); secretName(name) {
			return name + "=" + redacted
		}
		return p
	})
}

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
	if secretName(name) {
		return name + ": " + redacted
	}
	return hideInText(line)
}
