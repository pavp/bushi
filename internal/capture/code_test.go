package capture

import (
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
	} {
		c := NewCallCard(Call{"d.go", []byte(code), []byte(result)})
		shown := bodyText(Grid{append(c.code, c.result...)}) + c.Describe()
		if strings.Contains(shown, "hunter2") || strings.Contains(shown, "12345") {
			t.Errorf("%q shows\n%s", code, shown)
		}
	}
	c := NewCallCard(Call{"d.go", []byte("parse(\"max_tokens\", 5)"), []byte("5")})
	if shown := bodyText(Grid{append(c.code, c.result...)}); strings.Contains(shown, redacted) {
		t.Errorf("nothing secret, yet it shows %q", shown)
	}
}
