package capture

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Colors of a JSON body, from the card's palette.
const (
	jsonName  = ansi.BasicColor(4)
	jsonText  = ansi.BasicColor(2)
	jsonValue = ansi.BasicColor(3)
)

// Response is an HTTP response as curl -i printed it, its secrets already hidden.
type Response struct {
	Code   int
	Reason string
	Body   Grid
	// headers are the response's header lines, in order.
	headers []string
}

var (
	statusLine = regexp.MustCompile(`^HTTP/[\d.]+ (\d{3})(?: +([^\n]*))?(?:\n|$)`)
	// jsonLine is one line of indented JSON: its indent, its name, its value and what follows it.
	jsonLine = regexp.MustCompile(`^( *)("(?:[^"\\]|\\.)*")?(: )?(.*?)(,?)$`)
)

// ParseResponse reads the output of one request saved from curl -i; of several responses, as after a redirect, it
// keeps the last.
func ParseResponse(saved []byte) (Response, error) {
	text := strings.ReplaceAll(string(exitMark.ReplaceAll(saved, nil)), "\r\n", "\n")
	var r Response
	for {
		status := statusLine.FindStringSubmatch(text)
		if status == nil {
			break
		}
		r = Response{Reason: strings.TrimSpace(status[2])}
		r.Code, _ = strconv.Atoi(status[1])
		head, body, _ := strings.Cut(text[len(status[0])-strings.Count(status[0], "\n"):], "\n\n")
		for line := range strings.Lines(ansi.Strip(head)) {
			if line = strings.TrimSpace(line); line != "" {
				r.headers = append(r.headers, hideInHeader(line))
			}
		}
		text = body
	}
	if r.Code == 0 {
		return r, errors.New("no HTTP response in the saved output; save the request with curl -i, which prints the status line")
	}
	r.Body = bodyGrid(strings.TrimRight(text, "\n"))
	return r, nil
}

// Status is the code and its reason, the standard one when the server sent none, as in HTTP/2.
func (r Response) Status() string {
	reason := r.Reason
	if reason == "" {
		reason = http.StatusText(r.Code)
	}
	return strings.TrimSpace(fmt.Sprintf("%d %s", r.Code, reason))
}

// HeaderLines returns the lines of the header called name.
func (r Response) HeaderLines(name string) []string {
	var out []string
	for _, line := range r.headers {
		if got, _, _ := strings.Cut(line, ":"); strings.EqualFold(got, name) {
			out = append(out, line)
		}
	}
	return out
}

// bodyGrid lays out a body, a JSON one indented and colored with its values as the server wrote them.
func bodyGrid(body string) Grid {
	var indented bytes.Buffer
	if json.Indent(&indented, []byte(body), "", "  ") != nil {
		return Parse([]byte(hideInText(body)))
	}
	var g Grid
	// secretIn is the indent of the secret name whose list or object is being read, -1 outside one.
	secretIn := -1
	for _, line := range strings.Split(indented.String(), "\n") {
		m := jsonLine.FindStringSubmatch(line)
		indent, name, colon, value, comma := m[1], m[2], m[3], m[4], m[5]
		if colon == "" {
			name, value = "", name+value
		}
		if len(indent) == secretIn {
			secretIn = -1
		}
		secret := secretName(name)
		if secretIn < 0 && secret && (value == "{" || value == "[") {
			secretIn = len(indent)
		}
		var ink color.Color = jsonValue
		switch {
		case strings.HasPrefix(value, `"`):
			ink, value = jsonText, hideInText(value)
			if secret || secretIn >= 0 {
				value = `"` + redacted + `"`
			}
		case strings.ContainsAny(value, "{}[]"):
			ink = nil
		case strings.ContainsAny(value, "0123456789") && (secretIn >= 0 || secret && !countName.MatchString(name)):
			value = redacted
		}
		row := colored(indent, nil)
		row = append(row, colored(name, jsonName)...)
		row = append(row, colored(colon, nil)...)
		row = append(row, colored(value, ink)...)
		g.Lines = append(g.Lines, append(row, colored(comma, nil)...))
	}
	return g
}

// colored lays out one line of text in a color, nil for the card's own.
func colored(text string, fg color.Color) Line {
	line := Parse([]byte(text)).Lines[0]
	for i := range line {
		line[i].Style.FG = fg
	}
	return line
}
