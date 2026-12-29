package capture

import (
	"image"
	"maps"
	"strings"
	"testing"
)

func request(t *testing.T, line, role, saved string) Request {
	t.Helper()
	r, err := ParseRequest(line)
	if err != nil {
		t.Fatal(err)
	}
	r.Role, r.Response = role, parseResponse(t, saved)
	return r
}

func TestParseRequest(t *testing.T) {
	for line, want := range map[string][2]string{
		"DELETE /projects/42":                    {"DELETE", "/projects/42"},
		"get /a?page=2&token=abc":                {"GET", "/a?page=2&token=" + redacted},
		"GET https://ana:pw@x.test:8080/a/b?c=1": {"GET", "/a/b?c=1"},
		"GET http://localhost:3000":              {"GET", "/"},
	} {
		if r, err := ParseRequest(line); err != nil || r.Method != want[0] || r.Path != want[1] {
			t.Errorf("%q = %q %q, %v, want %q", line, r.Method, r.Path, err, want)
		}
	}
	for _, line := range []string{"", "/projects", "GET", "GET /a b"} {
		if _, err := ParseRequest(line); err == nil {
			t.Errorf("%q is taken as a request", line)
		}
	}
}

func TestRequestCardShowsRoleNamedHeadersAndBody(t *testing.T) {
	saved := "HTTP/1.1 302 Found\nDate: today\nLocation: /login\n\nmoved"
	for _, tc := range []struct {
		name, role, saved, want string
		headers                 []string
	}{
		{"headers stay out", "viewer", saved, "as viewer\nmoved", nil},
		{"but the one named", "viewer", saved, "as viewer\nLocation: /login\n\nmoved", []string{"location", "etag"}},
		{"no role", "", saved, "moved", nil},
		{"no body", "", "HTTP/1.1 204 No Content\n\n", "(no body)", nil},
	} {
		if got := bodyText(RequestCard(request(t, "GET /a", tc.role, tc.saved), tc.headers).Grid); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestRequestBarColorsTheStatusByItsClass(t *testing.T) {
	for saved, want := range map[string]uint32{
		"HTTP/2 201\n\n": palette.okTag, "HTTP/2 302\n\n": palette.tag, "HTTP/2 403\n\n": palette.badTag, "HTTP/2 500\n\n": palette.badTag,
	} {
		img, l := render(t, RequestCard(request(t, "DELETE /projects/42", "", saved), nil))
		for _, fill := range []uint32{palette.okTag, palette.tag, palette.badTag} {
			if got := countIn(img, l.bar(), colorAt(fill)) > 0; got != (fill == want) {
				t.Errorf("%q: tag %06x drawn = %v", saved, fill, got)
			}
		}
		if countIn(img, l.bar(), colorAt(palette.icon)) == 0 || countIn(img, l.bar(), colorAt(palette.ansi[1])) == 0 {
			t.Errorf("%q: the bar has no icon or no red DELETE", saved)
		}
		if n := countIn(img, l.card, colorAt(palette.cursor)) + countIn(img, l.card, colorAt(palette.prompt)); n != 0 {
			t.Errorf("%q: %d prompt or cursor pixels in a panel no shell printed", saved, n)
		}
	}
}

func TestRequestPairMarksChangesButNotTwoRoles(t *testing.T) {
	ok, no := "HTTP/1.1 200 OK\n\n{\"deleted\":true}", "HTTP/1.1 403 Forbidden\n\n{\"error\":\"needs admin\"}"
	p := RequestPair(request(t, "DELETE /a", "viewer", ok), request(t, "DELETE /a", "viewer", no), nil)
	if !maps.Equal(p.Before.Bands, map[int]Band{2: Removed}) || !maps.Equal(p.After.Bands, map[int]Band{2: Added}) || !p.SideBySide {
		t.Errorf("bands %v and %v, side by side %v; want line 2 of each and true", p.Before.Bands, p.After.Bands, p.SideBySide)
	}
	roles := RequestPair(request(t, "DELETE /a", "admin", ok), request(t, "DELETE /a", "viewer", no), nil)
	if len(roles.Before.Bands)+len(roles.After.Bands) != 0 {
		t.Errorf("two roles are marked as a change: %v and %v", roles.Before.Bands, roles.After.Bands)
	}
	if b, a := Render(roles.Before).Bounds(), Render(roles.After).Bounds(); b != a {
		t.Errorf("sizes %v and %v differ", b, a)
	}
}

func TestRequestTooLongForItsBarStacksThenIsCut(t *testing.T) {
	const ok = "HTTP/1.1 200 OK\n\nx"
	long := "GET /" + strings.Repeat("a", 40)
	if p := RequestPair(request(t, long, "", ok), request(t, long, "", ok), nil); p.SideBySide {
		t.Errorf("a path wider than half a page sits side by side")
	}
	short, l := render(t, RequestCard(request(t, "GET /a", "", ok), nil))
	cut, _ := render(t, RequestCard(request(t, long+strings.Repeat("b", 200), "", ok), nil))
	tag := image.Rect(l.card.Max.X-l.pad-90*scale, 0, cut.Bounds().Max.X, l.bar().Max.Y)
	if got, want := countIn(cut, tag, colorAt(palette.okText)), countIn(short, tag, colorAt(palette.okText)); got != want {
		t.Errorf("the status under a long path inks %d pixels, want the %d of a short one", got, want)
	}
}
