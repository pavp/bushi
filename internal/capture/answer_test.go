package capture

import (
	"fmt"
	"strings"
	"testing"
)

// marks writes passages back with one mark per style: <b>, <c> for code and <v> for a hidden secret.
func marks(ps []passage) string {
	var out []string
	for _, p := range ps {
		var b strings.Builder
		if p.marker != "" {
			fmt.Fprintf(&b, "%d%s ", p.level, p.marker)
		}
		if p.block {
			b.WriteString("block:")
		}
		for start := 0; start < len(p.text); {
			end := start + 1
			for end < len(p.text) && p.text[end].style == p.text[start].style {
				end++
			}
			text, s := plainText(p.text[start:end]), p.text[start].style
			if s.code && !p.block {
				text = "<c>" + text + "</c>"
			}
			if s.bold {
				text = "<b>" + text + "</b>"
			}
			if s.veiled {
				text = "<v>"
			}
			b.WriteString(text)
			start = end
		}
		out = append(out, b.String())
	}
	return strings.Join(out, "\n--\n")
}

func TestParseAnswerReadsMarkdown(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"paragraphs keep their line ends", "one\ntwo\n\nthree", "one\ntwo\n--\nthree"},
		{"bold and code", "**Bold** and `code`, **both `x` here**", "<b>Bold</b> and <c>code</c>, <b>both </b><b><c>x</c></b><b> here</b>"},
		{"emphasis loses its marks", "an *important* word", "an important word"},
		{"marks with no partner are text", "2 * 3 ** 4 `open, *.go and *.ts", "2 * 3 ** 4 `open, *.go and *.ts"},
		{"a mark inside a word is text", "2*3*4 and snake_case_name", "2*3*4 and snake_case_name"},
		{"escaped marks are text", `\*not bold\*`, "*not bold*"},
		{"code keeps its marks", "`a ** b` and ``a ` b``", "<c>a ** b</c> and <c>a ` b</c>"},
		{"lists", "- one\n  - two\n3. **three**\n   more", "0• one\n--\n1• two\n--\n03. <b>three</b>\nmore"},
		{"headings", "## A title ##\ntext", "<b>A title</b>\n--\ntext"},
		{"a code block keeps its spaces", "run:\n```sh\n  a **b**\n\n# c\n```\nend", "run:\n--\nblock:  a **b**\n\n# c\n--\nend"},
		{"a code block left open", "```\na", "block:a"},
		{"a table keeps its columns", "| a | b |\n|---|---|\n| 1 | 2 |\nend", "block:| a | b |\n|---|---|\n| 1 | 2 |\n--\nend"},
		{"unknown marks stay", "> quoted [link](https://x.test)", "> quoted [link](https://x.test)"},
		{"nothing", "", ""},
	} {
		if got := marks(parseAnswer(tc.in)); got != tc.want {
			t.Errorf("%s:\n%s\nwant\n%s", tc.name, got, tc.want)
		}
	}
}

func TestAnswerHidesSecrets(t *testing.T) {
	for in, want := range map[string]string{
		"**password**: `hunter2`, then go on":               "<b>password</b>: <v>",
		"Set `API_KEY=hunter2` first":                       "Set <c>API_KEY=</c><v>",
		"Your token is:\n\n```\nhunter2\n```":               "Your token is:\n--\nblock:<v>",
		"The API key:\n- hunter2":                           "The API key:\n--\n0• <v>",
		"| user | password |\n| ana | hunter2 |":            "block:<v>",
		"```json\n{\"token\": \"hunter2\", \"id\": 7}\n```": "block:{\"token\": \"<v>\", \"id\": 7}",
		"already ‹redacted› here":                           "already <v> here",
		"The token rules are:\n\nkeep them":                 "The token rules are:\n--\nkeep them",
	} {
		got := marks(parseAnswer(in))
		if strings.Contains(got, "hunter2") || got != want {
			t.Errorf("%q reads\n%s\nwant\n%s", in, got, want)
		}
	}
}
