package capture

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// inks writes each colored run of code as <ink:text>, plain text as it is.
func inks(lines []Line) string {
	names := map[string]string{}
	for name, rgb := range map[string]uint32{"muted": palette.muted, "string": palette.ansi[2], "value": palette.ansi[3], "call": palette.ansi[4], "word": palette.ansi[5]} {
		names[fmt.Sprint(colorAt(rgb))] = name
	}
	var out []string
	for _, l := range lines {
		text, last := "", ""
		for _, c := range l {
			name := names[fmt.Sprint(c.Style.FG)]
			if name != last {
				if last != "" {
					text += ">"
				}
				if name != "" {
					text += "<" + name + ":"
				}
				last = name
			}
			text += c.Text
		}
		if last != "" {
			text += ">"
		}
		out = append(out, text)
	}
	return strings.Join(out, "\n")
}

func TestCodeIsColoredAsMostLanguagesRead(t *testing.T) {
	for in, want := range map[string]string{
		"import { parsePrice } from \"prices\"\n\nparsePrice('1 €')": "<word:import> { parsePrice } <word:from> <string:\"prices\">\n\n<call:parsePrice>(<string:'1 €'>)",
		"x = 12.5 # a note\nthis.#id = true":                         "x = <value:12.5> <muted:# a note>\n<value:this>.#id = <value:true>",
		"// one\nf(\"http://x\") /* a\nb */ + `t`":                   "<muted:// one>\n<call:f>(<string:\"http://x\">) <muted:/* a>\n<muted:b */> + <string:`t`>",
		"\tif a > b":     "    <word:if> a > b",
		"say(\"unclosed": "<call:say>(\"unclosed",
	} {
		if got := inks(colorCode(in, false)); got != want {
			t.Errorf("%q reads\n%s\nwant\n%s", in, got, want)
		}
	}
}

func TestCallPairMarksTheResult(t *testing.T) {
	code := []byte("import x\nparse(\"1\")\n")
	b, a, side := NewCallPair(Call{"driver.ts", code, []byte("NaN\n")}, Call{"driver.ts", code, []byte("1234.5\nEUR\n")})
	if !side || !b.Marked() || !a.Marked() || b.Describe() != "driver.ts prints NaN" || a.Describe() != "driver.ts prints 1234.5 and 1 more" {
		t.Errorf("side by side %v; %q marked %v; %q marked %v", side, b.Describe(), b.Marked(), a.Describe(), a.Marked())
	}
	before, after := b.Render(), a.Render()
	if before.Rect != after.Rect || before.Rect.Dx() >= soloPx*scale {
		t.Errorf("the sides are %v and %v", before.Rect, after.Rect)
	}
	if countIn(before, before.Rect, colorAt(palette.removedTint)) == 0 || countIn(after, after.Rect, colorAt(palette.addedTint)) == 0 {
		t.Error("the results are not marked")
	}
	if b, a, _ = NewCallPair(Call{"d", code, []byte("1")}, Call{"d", code, []byte("1")}); b.Marked() || a.Marked() {
		t.Error("equal results are marked")
	}
	long := []byte(strings.Repeat("result ", 20))
	if _, a, side = NewCallPair(Call{"d", code, []byte("1")}, Call{"d", code, long}); side || a.Render().Rect.Dx() != soloPx*scale {
		t.Error("a long result stays beside the other")
	}
	if none := NewCallCard(Call{"d", code, nil}); none.Describe() != "d prints (nothing printed)" {
		t.Errorf("no output reads %q", none.Describe())
	}
}

func TestCallHidesEveryValueOnceItNamesASecret(t *testing.T) {
	for code, result := range map[string]string{
		"print(getToken())": "hunter2", "login(\"hunter2\", password)": "ok hunter2", "// hunter2\nlet apiKey = 'hunter2'": "", "check()": "password: hunter2",
		"password = \"\"\"\nhunter2\n\"\"\"": "1", "otp(12345)": "12345", "auth(\"hunter2": "x", "m := map[string]List<int>{\"token\": `hunter2`}": "hunter2",
		"key = 1\nprivate_key = \"-----BEGIN\nMIIEhunter2abc\n-----\"": "1", "password = <<~X\n  hunter2\nX": "1", "password = \"abc\\\nhunter2\"": "1",
		"let s = r#\"{\"password\":\"hunter2\"}\"#;": "1", "password.replace(/\"/g, \"hunter2\")": "1", "`${password + `a`} hunter2`": "1",
		"select password -- hunter2": "1", "API_TOKEN=hunter2 run": "1", "connect(\"postgres://admin:hunter2@db/app\")": "1", "open()": "postgres://admin:hunter2@db/app",
		"read(\"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJodW50ZXIyIn0.hunter2hunter2hunter2\")": "1",
	} {
		c := NewCallCard(Call{"d.go", []byte(code), []byte(result)})
		shown := bodyText(Grid{append(c.code, c.result...)}) + c.Describe()
		if strings.Contains(shown, "hunter2") || strings.Contains(shown, "12345") {
			t.Errorf("%q shows\n%s", code, shown)
		}
	}
	c := NewCallCard(Call{"password is hunter2", []byte("if verifyToken(\"hunter2\", 5) {"), []byte("5")})
	if shown, want := bodyText(Grid{c.code}), "if verifyToken("+redacted+", "+redacted+") {"; shown != want || strings.Contains(c.Describe(), "hunter2") {
		t.Errorf("reads %q as %q, want %q", shown, c.Describe(), want)
	}
	c = NewCallCard(Call{"d.go", []byte("parse(\"max_tokens\", 5)"), []byte("5")})
	if shown := bodyText(Grid{append(c.code, c.result...)}); strings.Contains(shown, redacted) {
		t.Errorf("nothing secret, yet it shows %q", shown)
	}
}

func TestCallPairHidesWhatEitherSideNames(t *testing.T) {
	for _, tc := range []struct{ code, before, after string }{
		{"mask(\"hunter2\")", "password=hunter2", "***"}, {"show(user)", "password: hunter2", "hunter2"}, {"show(user)", "hunter2", "password: hunter2"},
	} {
		b, a, _ := NewCallPair(Call{"d.js", []byte(tc.code), []byte(tc.before)}, Call{"d.js", []byte(tc.code), []byte(tc.after)})
		for _, c := range []CallCard{b, a} {
			if shown := bodyText(Grid{append(c.code, c.result...)}) + c.Describe(); strings.Contains(shown, "hunter2") {
				t.Errorf("%v shows\n%s", tc, shown)
			}
			if !c.Marked() {
				t.Errorf("%v: a hidden change is not marked", tc)
			}
		}
	}
}

func TestCallShowsAPlainAnswerAboutASecret(t *testing.T) {
	code := []byte("verifyToken(\"hunter2\")")
	b, a, _ := NewCallPair(Call{"d.js", code, []byte("false\n")}, Call{"d.js", code, []byte("true\nhunter2\n")})
	if b.Describe() != "d.js prints false" || a.Describe() != "d.js prints "+redacted {
		t.Errorf("reads %q and %q", b.Describe(), a.Describe())
	}
}

func TestCallDescribesItsFirstTextLine(t *testing.T) {
	if got := NewCallCard(Call{"d", []byte("x()"), []byte("\n\nready\n")}).Describe(); got != "d prints ready and 2 more" {
		t.Errorf("reads %q", got)
	}
}

func TestCallShowsThatItsProgramFailed(t *testing.T) {
	code := []byte("parse(\"1\")")
	saved := func(text string, exit int) Call { return Call{"d.js", code, WithExit([]byte(text), exit)} }
	failed, passed := NewCallCard(saved("1\n", 3)), NewCallCard(saved("1\n", 0))
	if got := failed.Describe(); got != "d.js prints 1, exit 3" {
		t.Errorf("a failed program reads %q", got)
	}
	if got := passed.Describe(); got != "d.js prints 1" {
		t.Errorf("a program that ends well reads %q", got)
	}
	plain := NewCallCard(Call{"d.js", code, []byte("1\n")}).Render()
	if !bytes.Equal(passed.Render().Pix, plain.Pix) {
		t.Error("a program that ends well is not drawn as before")
	}
	if got := failed.label(); got.tag != "exit 3" || got.fill != palette.badTag || got.tagInk != palette.badText || bytes.Equal(failed.Render().Pix, plain.Pix) {
		t.Errorf("a failed program's bar says %+v", got)
	}
	if b, a, _ := NewCallPair(saved("1\n", 1), saved("1\n", 0)); !b.Marked() || !a.Marked() || b.Describe() != "d.js prints 1, exit 1" {
		t.Errorf("one side failed with the same text: marked %v and %v, %q", b.Marked(), a.Marked(), b.Describe())
	}
	if b, a, _ := NewCallPair(Call{"d.js", code, []byte("1\n")}, saved("1\n", 0)); b.Marked() || a.Marked() {
		t.Error("the same result is marked when only one side saved its exit code")
	}
}
