package capture

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// writeTestPNG writes a w x h PNG named name in dir; drawn adds the alt chunk bushi capture writes, marking it 2x.
func writeTestPNG(t *testing.T, dir, name string, w, h int, drawn bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	if drawn {
		body := []byte("bushi:alt\x00\x00\x00\x00\x00" + name)
		chunk := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
		chunk = append(append(chunk, "iTXt"...), body...)
		chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
		at := 8 + 25 // signature, then the IHDR chunk
		data = append(append(append([]byte{}, data[:at]...), chunk...), data[at:]...)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return data
}

func dataURI(data []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
}

func TestRenderHTMLShowsEveryCardInOrder(t *testing.T) {
	dir := t.TempDir()
	drawn := writeTestPNG(t, dir, "run.png", 400, 100, true)
	before := writeTestPNG(t, dir, "b.png", 100, 40, false)
	after := writeTestPNG(t, dir, "a.png", 100, 40, false)
	writeTestPNG(t, dir, "r.png", 120, 80, false)
	writeTestPNG(t, dir, "s.png", 110, 80, false)
	b, err := ParseBlock(block(
		"### First card", "", "```", "make check", "```", "", "![Run, 7 lines](./run.png)", "", "Count: tried once.",
		"", "### Second card", "", "**Before**", "", "![Before: x](./b.png)", "", "**After**", "", "![After: x](./a.png)", "", "Input: same run.",
		"", "### Third card", "", "| Reference | Before | After |", "|---|---|---|", "| ![Reference: y](./r.png) | not run on main | ![After: y](./s.png) |",
		"", "### Fourth card", "", "./drag.mp4", "", "Input: 14 s."))
	if err != nil {
		t.Fatal(err)
	}
	out, err := RenderHTML(b, dir)
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)
	last := 0
	for _, want := range []string{"<h2>First card</h2>", "<h2>Second card</h2>", "<h2>Third card</h2>", "<h2>Fourth card</h2>"} {
		at := strings.Index(html, want)
		if at < last {
			t.Fatalf("%q missing or out of order", want)
		}
		last = at
	}
	for _, want := range []string{
		"Check 1 of 4", "Check 4 of 4", "4 checks",
		"<code>make check</code>",
		"<b>Count:</b> tried once.", "<b>Input:</b> same run.", "<b>Input:</b> 14 s.",
		`src="` + dataURI(drawn) + `" width="200" height="50" alt="Run, 7 lines"`,
		`src="` + dataURI(before) + `" width="100" height="40" alt="Before: x"`,
		`src="` + dataURI(after) + `" width="100" height="40" alt="After: x"`,
		`class="tv tv-b"`,
		`class="tv tv-2" checked`,
		"not run on main",
		"Video in the pull request description.",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(html, "<img ") != 5 {
		t.Errorf("%d images, want 5", strings.Count(html, "<img "))
	}
}

func TestRenderHTMLStacksPairsTooWideToSitSideBySide(t *testing.T) {
	dir := t.TempDir()
	for name, w := range map[string]int{"wide1.png": 1200, "wide2.png": 1000, "small1.png": 300, "small2.png": 280} {
		writeTestPNG(t, dir, name, w, 100, false)
	}
	for _, tc := range []struct{ left, right, want string }{
		{"wide1.png", "wide2.png", `class="stack"`},
		{"small1.png", "small2.png", `class="row"`},
	} {
		b, err := ParseBlock(block("### T", "", "| Before | After |", "|---|---|", "| ![b](./"+tc.left+") | ![a](./"+tc.right+") |"))
		if err != nil {
			t.Fatal(err)
		}
		out, err := RenderHTML(b, dir)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), tc.want) {
			t.Errorf("%s and %s: no %s", tc.left, tc.right, tc.want)
		}
	}
}

func TestRenderHTMLSwitchesOnlyBetweenABeforeAndAnAfter(t *testing.T) {
	dir := t.TempDir()
	writeTestPNG(t, dir, "one.png", 100, 40, false)
	writeTestPNG(t, dir, "two.png", 100, 40, false)
	for _, tc := range []struct {
		left, right string
		switches    bool
	}{{"Before", "After", true}, {"Before (main branch)", "After", true}, {"viewer", "admin", false}, {"Reference", "After", false}} {
		b, err := ParseBlock(block("### T", "", "| "+tc.left+" | "+tc.right+" |", "|---|---|", "| ![x](./one.png) | ![y](./two.png) |"))
		if err != nil {
			t.Errorf("%s and %s: %v", tc.left, tc.right, err)
			continue
		}
		out, err := RenderHTML(b, dir)
		if err != nil {
			t.Fatal(err)
		}
		html := string(out)
		if got := strings.Contains(html, `class="toggle"`); got != tc.switches || !tc.switches && !strings.Contains(html, `class="row"`) {
			t.Errorf("%s and %s of one size switch in place: %v, want %v", tc.left, tc.right, got, tc.switches)
		}
		for _, label := range []string{tc.left, tc.right} {
			if !strings.Contains(html, ">"+label+"</figcaption>") {
				t.Errorf("%s and %s: the page lacks the label %s", tc.left, tc.right, label)
			}
		}
	}
}

func TestRenderHTMLIsInertAndEscapesBlockText(t *testing.T) {
	dir := t.TempDir()
	writeTestPNG(t, dir, "x.png", 10, 10, false)
	b, err := ParseBlock(block(
		"### <script>alert(1)</script> --> <b>bold</b> -- end", "",
		"```", "</code><script>alert(2)</script>", "```", "",
		`![" onerror="alert(3)"><img src=x onerror=alert(4)>](./x.png)`, "",
		`Input: "x" onload=alert(5) https://example.com`))
	if err != nil {
		t.Fatal(err)
	}
	out, err := RenderHTML(b, dir)
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)
	// The header comment repeats block text for a reader of the source; markup is checked after it.
	page := html[strings.Index(html, "-->"):]
	for _, bad := range []*regexp.Regexp{
		regexp.MustCompile(`(?i)<script`), regexp.MustCompile(`(?i)<link`), regexp.MustCompile(`(?i)\shref=`),
		regexp.MustCompile(`(?i)url\(`), regexp.MustCompile(`<b>bold`),
	} {
		if loc := bad.FindStringIndex(page); loc != nil {
			t.Errorf("found %s: %q", bad, page[max(0, loc[0]-40):min(len(page), loc[1]+40)])
		}
	}
	attr := regexp.MustCompile(`\s([^\s"'=<>/]+)(?:="[^"]*")?`)
	for _, tag := range regexp.MustCompile(`<[a-zA-Z][^>]*>`).FindAllString(page, -1) {
		for _, a := range attr.FindAllStringSubmatch(tag, -1) {
			if strings.HasPrefix(strings.ToLower(a[1]), "on") {
				t.Errorf("event handler attribute %q in %q", a[1], tag)
			}
		}
	}
	if !strings.HasPrefix(html, "<!doctype html>\n<html lang=\"en\">\n<head>\n<!--\n") {
		t.Errorf("does not open with the header comment: %q", html[:min(80, len(html))])
	}
	if n := strings.Count(html, "-->"); n != 1 {
		t.Errorf("%d comment ends, want only the header's", n)
	}
	header := html[:strings.Index(html, "-->")]
	for _, want := range []string{"Click Preview", "No scripts, no event handlers, no links, no external requests; images are embedded PNGs.", "alert(1)", "Input: "} {
		if !strings.Contains(header, want) {
			t.Errorf("header comment lacks %q", want)
		}
	}
	for _, src := range regexp.MustCompile(`\ssrc="([^"]*)"`).FindAllStringSubmatch(html, -1) {
		if !strings.HasPrefix(src[1], "data:image/png;base64,") {
			t.Errorf("an image loads %q", src[1])
		}
	}
}

func TestRenderHTMLRefusesAnImageThatIsNotAPNG(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.png"), []byte("GIF89a"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := ParseBlock(block("### T", "", "![x](./x.png)"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RenderHTML(b, dir); err == nil || !strings.Contains(err.Error(), "x.png is not a PNG") {
		t.Fatalf("got %v", err)
	}
}

func TestRenderHTMLTagsABeforeThatSaysWhereAsABefore(t *testing.T) {
	dir := t.TempDir()
	writeTestPNG(t, dir, "b.png", 100, 40, false)
	writeTestPNG(t, dir, "a.png", 100, 40, false)
	b, err := ParseBlock(block("### T", "", "**Before (main branch)**", "", "![b](./b.png)", "", "**After**", "", "![a](./a.png)"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := RenderHTML(b, dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<figcaption class="tag before">Before (main branch)</figcaption>`; !strings.Contains(string(out), want) {
		t.Errorf("page lacks %s", want)
	}
}
