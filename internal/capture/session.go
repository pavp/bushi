package capture

import (
	"image"
	"image/draw"
	"strings"
	"unicode"
)

// Session is what a person asked an assistant and what it answered, in Markdown.
type Session struct{ Request, Answer string }

// Session measures at 1x.
const (
	sidePx       = 16
	requestPadPx = 12
	requestLabel = 20
	answerPadPx  = 14
)

// read parses both sides, their secrets hidden; a name in one hides the values of both.
func (s Session) read() (request, answer []passage) {
	request, answer = parseAnswer(s.Request), parseAnswer(s.Answer)
	named := namesSecretIn(request) || namesSecretIn(answer)
	return hidePassages(request, named), hidePassages(answer, named)
}

// Asked is the request on one line, its secrets hidden.
func (s Session) Asked() string {
	var out []string
	request, _ := s.read()
	for _, p := range request {
		out = append(out, strings.Fields(p.plain())...)
	}
	return strings.Join(out, " ")
}

// Words is how many words the answer has, its marks aside.
func (s Session) Words() int {
	n := 0
	for _, w := range strings.Fields(s.Answer) {
		if strings.ContainsFunc(w, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			n++
		}
	}
	return n
}

// RenderSession draws s as a conversation: the request in a strip, then the answer as it reads once formatted.
func RenderSession(s Session) *image.NRGBA {
	fs := newReadingFaces()
	width := windowWidth() - 2*sidePx*scale
	request, answered := s.read()
	for i := range request {
		request[i].text = bolded(request[i].text)
	}
	asked := fs.lay(request, width)
	answer := fs.lay(answered, width)
	strip := (2*requestPadPx+requestLabel)*scale + asked.height
	line := borderPx * scale

	img, body := newWindow(windowWidth(), strip+line+2*answerPadPx*scale+answer.height, barLabel{icon: speechIcon, name: "Session", nameInk: palette.path})
	at := image.Pt(body.Min.X+sidePx*scale, body.Min.Y)
	draw.Draw(img, image.Rect(body.Min.X, at.Y, body.Max.X, at.Y+strip), image.NewUniform(colorAt(palette.strip)), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(body.Min.X, at.Y+strip, body.Max.X, at.Y+strip+line), image.NewUniform(colorAt(palette.tag)), image.Point{}, draw.Src)
	drawLabel(img, image.Pt(at.X, at.Y+requestPadPx*scale), "Request")
	asked.draw(img, fs, at.Add(image.Pt(0, (requestPadPx+requestLabel)*scale)), colorAt(palette.strong))
	answer.draw(img, fs, at.Add(image.Pt(0, strip+line+answerPadPx*scale)), colorAt(palette.fg))
	return img
}
