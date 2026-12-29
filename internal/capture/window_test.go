package capture

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func countIn(img *image.NRGBA, r image.Rectangle, want color.NRGBA) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.NRGBAAt(x, y) == want {
				n++
			}
		}
	}
	return n
}

func TestWindowBarNamesTheProgram(t *testing.T) {
	for _, tc := range []struct{ command, title, want string }{
		{command: "npm run e2e", want: "npm"},
		{command: "/usr/local/bin/bushi doctor", want: "bushi"},
		{command: "CI=1 LANG=C go test ./...", want: "go"},
		{command: "", want: "output"},
		{title: "Plan the export", want: "output"},
	} {
		if got := barName(Card{Command: tc.command, Title: tc.title}); got != tc.want {
			t.Errorf("bar of %q names %q, want %q", tc.command+tc.title, got, tc.want)
		}
	}
	img, l := render(t, Card{Command: "npm test", Grid: Parse([]byte("ok"))})
	if countIn(img, l.bar(), colorAt(palette.bar)) == 0 || countIn(img, l.bar(), colorAt(palette.muted)) == 0 {
		t.Errorf("the bar has no background or no name")
	}
}

func TestWindowBarShowsTheExitCode(t *testing.T) {
	zero, one := 0, 1
	for _, tc := range []struct {
		name    string
		exit    *int
		ok, bad bool
	}{{"passed", &zero, true, false}, {"failed", &one, false, true}, {"unknown", nil, false, false}} {
		img, l := render(t, Card{Command: "x", Grid: Parse([]byte("out")), Exit: tc.exit})
		if got := countIn(img, l.bar(), colorAt(palette.okTag)) > 0; got != tc.ok {
			t.Errorf("%s: green tag drawn = %v, want %v", tc.name, got, tc.ok)
		}
		if got := countIn(img, l.bar(), colorAt(palette.badTag)) > 0; got != tc.bad {
			t.Errorf("%s: red tag drawn = %v, want %v", tc.name, got, tc.bad)
		}
	}
}

func TestWindowEndsInAPromptOnlyAfterACommand(t *testing.T) {
	img, l := render(t, Card{Command: "x", Grid: Parse([]byte("out"))})
	if n := inCell(img, l, 2, 2, colorAt(palette.cursor)); n < l.cellW*l.cellW {
		t.Errorf("the row after the output inks %d cursor pixels, want a block", n)
	}
	titled, tl := render(t, Card{Title: "x", Grid: Parse([]byte("out"))})
	if titled.Bounds().Dy() != img.Bounds().Dy()-l.lineH {
		t.Errorf("a titled card is %d px tall, a command's %d, want one row less", titled.Bounds().Dy(), img.Bounds().Dy())
	}
	if countIn(titled, tl.card, colorAt(palette.cursor)) != 0 {
		t.Errorf("a titled card, which no command printed, ends in a prompt")
	}
}

func TestWindowPromptFollowsTheShorterSideOfAPair(t *testing.T) {
	p := DiffCards(Card{Command: "x"}, []byte("a"), []byte("a\nb\nc"))
	before, l := render(t, p.Before)
	if inCell(before, l, 2, 2, colorAt(palette.cursor)) == 0 {
		t.Errorf("the closing prompt is not right after the before's one line")
	}
}

func TestWindowBarSkipsQuotedVariableValues(t *testing.T) {
	for command, want := range map[string]string{`MSG="hello world" node app.js`: "node", `A='x y' B=2 go test`: "go"} {
		if got := barName(Card{Command: command}); got != want {
			t.Errorf("bar of %s names %q, want %q", command, got, want)
		}
	}
}

func TestWindowBarCutsALongName(t *testing.T) {
	one := 1
	name := strings.Repeat("n", 130)
	img, l := render(t, Card{Command: name, Grid: Parse([]byte("out")), Exit: &one})
	outside := image.Rect(l.card.Max.X, 0, img.Bounds().Max.X, img.Bounds().Max.Y)
	if countIn(img, outside, color.NRGBA{}) != outside.Dx()*outside.Dy() {
		t.Errorf("a long name is drawn past the window")
	}
	short, _ := render(t, Card{Command: "n", Grid: Parse([]byte("out")), Exit: &one})
	if got, want := countIn(img, l.bar(), colorAt(palette.badText)), countIn(short, l.bar(), colorAt(palette.badText)); got != want {
		t.Errorf("the exit tag under a long name inks %d pixels, want the %d of a short one", got, want)
	}
}

func TestWindowMarksNothingInAnEmptyOutput(t *testing.T) {
	p := DiffCards(Card{Command: "x"}, nil, []byte("new"))
	img, l := render(t, p.Before)
	if n := countIn(img, l.card, colorAt(palette.removed)); n != 0 {
		t.Errorf("an empty before draws %d mark pixels, want none", n)
	}
}
