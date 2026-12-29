package capture

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func bodyText(g Grid) string {
	var rows []string
	for _, l := range g.Lines {
		rows = append(rows, l.Text())
	}
	return strings.Join(rows, "\n")
}

func parseResponse(t *testing.T, saved string) Response {
	t.Helper()
	r, err := ParseResponse([]byte(saved))
	if err != nil {
		t.Fatalf("ParseResponse(%q): %v", saved, err)
	}
	return r
}

func TestParseResponseReadsStatusHeadersAndBody(t *testing.T) {
	for _, tc := range []struct {
		name, saved, status, body string
	}{
		{"saved from a terminal", "HTTP/1.1 403 Forbidden\n\x1b[1mContent-Type\x1b[0m: application/json\n\n{\"error\":\"needs admin\"}\x1b]133;D;0\x07",
			"403 Forbidden", "{\n  \"error\": \"needs admin\"\n}"},
		{"saved through a redirect", "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\n\r\nhello\r\n", "200 OK", "hello"},
		{"no reason sent", "HTTP/2 404 \nx: y\n\n", "404 Not Found", ""},
		{"unknown code", "HTTP/2 599\n\n", "599", ""},
		{"no body", "HTTP/1.1 204 No Content\nDate: today", "204 No Content", ""},
		{"the last of several", "HTTP/1.1 100 Continue\n\nHTTP/1.1 302 Found\nLocation: /b\n\nHTTP/1.1 201 Created\n\ndone", "201 Created", "done"},
	} {
		r := parseResponse(t, tc.saved)
		if got := r.Status(); got != tc.status {
			t.Errorf("%s: status %q, want %q", tc.name, got, tc.status)
		}
		if got := bodyText(r.Body); got != tc.body {
			t.Errorf("%s: body %q, want %q", tc.name, got, tc.body)
		}
	}
	r := parseResponse(t, "HTTP/1.1 302 Found\nX-A: 1\n\x1b[1mLocation\x1b[0m: /login\nx-a: 2\n\n")
	if got := strings.Join(r.HeaderLines("location"), "|"); got != "Location: /login" {
		t.Errorf("location = %q", got)
	}
	if got := strings.Join(r.HeaderLines("X-A"), "|"); got != "X-A: 1|x-a: 2" {
		t.Errorf("a repeated header = %q, want both", got)
	}
}

func TestParseResponseRefusesOutputWithoutAResponse(t *testing.T) {
	for _, saved := range []string{"", "{\"ok\":true}\n", "curl: (7) Failed to connect"} {
		if _, err := ParseResponse([]byte(saved)); err == nil || !strings.Contains(err.Error(), "curl -i") {
			t.Errorf("%q: error %v, want it to name curl -i", saved, err)
		}
	}
}

func TestResponseBodyKeepsWhatTheServerSent(t *testing.T) {
	const head = "HTTP/1.1 200 OK\n\n"
	for _, tc := range []struct{ name, body, want string }{
		{"order, long numbers and escapes", `{"z":12345678901234567890,"a":1.50,"u":"\u00e9 \"x\", y"}`,
			"{\n  \"z\": 12345678901234567890,\n  \"a\": 1.50,\n  \"u\": \"\\u00e9 \\\"x\\\", y\"\n}"},
		{"empty containers", `{"a":[],"b":{}}`, "{\n  \"a\": [],\n  \"b\": {}\n}"},
		{"not JSON", "a: 1\n  b\n{", "a: 1\n  b\n{"},
	} {
		if got := bodyText(parseResponse(t, head+tc.body).Body); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestResponseBodyColorsJSON(t *testing.T) {
	g := parseResponse(t, "HTTP/1.1 200 OK\n\n"+`{"name":"Ana","age":3,"admin":true,"team":null,"tags":["x"]}`).Body
	for row, want := range map[int]struct {
		text  string
		color ansi.BasicColor
	}{1: {`"Ana"`, jsonText}, 2: {"3", jsonValue}, 3: {"true", jsonValue}, 4: {"null", jsonValue}, 6: {`"x"`, jsonText}} {
		line := g.Lines[row]
		at := strings.LastIndex(line.Text(), want.text)
		if at < 0 || line[at].Style.FG != want.color {
			t.Errorf("row %d %q: %s is not drawn in color %v", row, line.Text(), want.text, want.color)
		}
	}
	if name := g.Lines[1][2]; name.Text != `"` || name.Style.FG != jsonName {
		t.Errorf("a name starts with %+v, want it in color %v", name, jsonName)
	}
	if colon := g.Lines[1][8]; colon.Text != ":" || colon.Style.FG != nil {
		t.Errorf("after the name comes %+v, want a plain colon", colon)
	}
}

func TestResponseHidesSecrets(t *testing.T) {
	const secret = "s3cr3t-9"
	saved := "HTTP/1.1 200 OK\n" +
		"Set-Cookie: sid=" + secret + "; Path=/; HttpOnly\n" +
		"X-Api-Key: " + secret + "\n" +
		"Location: /cb?access_token=" + secret + "&page=2\n\n"
	for _, body := range []string{
		`{"accessToken":"` + secret + `","n":1}`,
		`{"client_secret":"` + secret + `"}`,
		`{"password":"a\"` + secret + `"}`,
		`{"tokens":["` + secret + `",{"value":"` + secret + `"}],"n":1}`,
		`{"next":"https://x.test/?page=2&token=` + secret + `"}`,
		`{"download":"/file?expires=1&sig=` + secret + `"}`,
		"access_token=" + secret + "&n=1",
	} {
		r := parseResponse(t, saved+body)
		if got := bodyText(r.Body); strings.Contains(got, secret) || !strings.Contains(got, redacted) {
			t.Errorf("body %s is drawn as %s", body, got)
		}
	}
	r := parseResponse(t, saved+`{"tokens":["x"],"after":"kept","max_tokens":100,"password_set":true,"token":null}`)
	for name, want := range map[string]string{
		"set-cookie": "Set-Cookie: sid=" + redacted + "; Path=/; HttpOnly",
		"x-api-key":  "X-Api-Key: " + redacted,
		"location":   "Location: /cb?access_token=" + redacted + "&page=2",
	} {
		if got := strings.Join(r.HeaderLines(name), "|"); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for _, want := range []string{`"after": "kept"`, `"max_tokens": 100`, `"password_set": true`, `"token": null`} {
		if got := bodyText(r.Body); !strings.Contains(got, want) {
			t.Errorf("body %s lost %s", got, want)
		}
	}
	if got := bodyText(parseResponse(t, "HTTP/1.1 200 OK\n\n"+`{"password":123456}`).Body); strings.Contains(got, "123456") {
		t.Errorf("a numeric password is drawn: %s", got)
	}
}
