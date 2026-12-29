package capture

import (
	"image"
	"strings"
	"testing"
)

func TestSessionShowsTheRequestThenTheAnswer(t *testing.T) {
	img := RenderSession(Session{Request: "Add the command", Answer: "Done with `code`."})
	strip := find(t, img, colorAt(palette.strip), img.Rect)
	code := find(t, img, colorAt(palette.code), img.Rect)
	if code.Y <= strip.Y {
		t.Errorf("the answer starts at %d, the request at %d", code.Y, strip.Y)
	}
	head := image.Rect(0, strip.Y, img.Rect.Max.X, code.Y-2*answerPadPx)
	if countIn(img, head, colorAt(palette.strong)) == 0 || countIn(img, head, colorAt(palette.muted)) == 0 {
		t.Error("the strip lacks the request or its label")
	}
	if img.NRGBAAt(0, 0).A != 0 || img.Rect.Dx() != soloPx*scale {
		t.Errorf("the image is %d wide with a corner of %v", img.Rect.Dx(), img.NRGBAAt(0, 0))
	}
	if long := RenderSession(Session{Request: strings.Repeat("a long request ", 20), Answer: "Done."}); long.Rect.Dy() <= img.Rect.Dy() {
		t.Error("a long request takes no more room")
	}
}

func TestSessionHoldsNothingOfASecret(t *testing.T) {
	a := RenderSession(Session{Request: "use token: a", Answer: "password: b"})
	b := RenderSession(Session{Request: "use token: hunter2", Answer: "password: correct-horse"})
	if string(a.Pix) != string(b.Pix) {
		t.Error("two secrets give two images")
	}
}
