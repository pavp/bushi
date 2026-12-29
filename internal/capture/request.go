package capture

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// Request is an HTTP request and the response it got, drawn as a panel instead of a terminal.
type Request struct {
	Method, Path string
	// Role is who made the request, empty when it does not matter.
	Role     string
	Response Response
}

var requestLine = regexp.MustCompile(`^([A-Za-z]+)\s+((?:/|https?://)\S*)$`)

// ParseRequest reads "<method> <path>"; the path may be a whole URL.
func ParseRequest(line string) (Request, error) {
	m := requestLine.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return Request{}, errors.New("the request is not a method and path, such as \"GET /projects/42\", with no space in the path")
	}
	return Request{Method: strings.ToUpper(m[1]), Path: cleanPath(m[2])}, nil
}

// cleanPath keeps the path and the query of a whole URL, with its secrets hidden.
func cleanPath(path string) string {
	if scheme := strings.Index(path, "://"); scheme > 0 && !strings.ContainsAny(path[:scheme], "/?") {
		if _, err := url.Parse(path); err != nil {
			// Where its host ends is unknown, and a password may come before it.
			return redacted
		}
		host := scheme + len("://")
		end := strings.IndexAny(path[host:], "/?#")
		if end < 0 {
			return "/"
		}
		if path = path[host+end:]; path[0] != '/' {
			path = "/" + path
		}
	}
	return hideInMessage(hideInText(path))
}

var methodInk = map[string]uint32{"GET": palette.ansi[4], "POST": palette.ansi[2], "PUT": palette.ansi[3], "PATCH": palette.ansi[3], "DELETE": palette.ansi[1]}

func (r *Request) label() barLabel {
	b := barLabel{icon: arrowsIcon, lead: r.Method, name: r.Path, tag: r.Response.Status(),
		leadInk: palette.path, nameInk: palette.path, fill: palette.tag, tagInk: palette.tagText}
	if ink, known := methodInk[r.Method]; known {
		b.leadInk = ink
	}
	switch code := r.Response.Code; {
	case code >= 200 && code < 300:
		b.fill, b.tagInk = palette.okTag, palette.okText
	case code >= 400:
		b.fill, b.tagInk = palette.badTag, palette.badText
	}
	return b
}

// RequestCard is the panel of one request: its role, the response headers named, then the body.
func RequestCard(r Request, headers []string) Card {
	muted := colorAt(palette.muted)
	var g Grid
	if r.Role != "" {
		g.Lines = append(g.Lines, colored("as "+r.Role, muted))
	}
	shown := false
	for _, name := range headers {
		for _, line := range r.Response.HeaderLines(name) {
			g.Lines, shown = append(g.Lines, colored(line, nil)), true
		}
	}
	switch {
	case !r.Response.Body.hasText():
		g.Lines = append(g.Lines, colored("(no body)", muted))
	case shown:
		g.Lines = append(append(g.Lines, nil), r.Response.Body.Lines...)
	default:
		g.Lines = append(g.Lines, r.Response.Body.Lines...)
	}
	return Card{Request: &r, Grid: g}
}

// RequestPair compares the panels of one request; two roles are two results of one side, so nothing is marked.
func RequestPair(before, after Request, headers []string) Pair {
	p := Pair{Before: RequestCard(before, headers), After: RequestCard(after, headers)}
	if before.Role == after.Role {
		bOnly, aOnly := diffLines(p.Before.Grid.Lines, p.After.Grid.Lines)
		p.Before.Bands, p.After.Bands = bands(bOnly, Removed), bands(aOnly, Added)
	}
	p.fit()
	return p
}
