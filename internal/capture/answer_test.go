package capture

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// hiddenAnswer is an answer as a session with a plain request shows it.
func hiddenAnswer(answer string) []passage {
	_, out := Session{Answer: answer}.read()
	return out
}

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
		"```json\n{\"token\": \"hunter2\", \"id\": 7}\n```": "block:<v>",
		"already ‹redacted› here":                           "already <v> here",
		"The token rules are:\n\nkeep them":                 "The token rules are:\n--\n<v>",
	} {
		got := marks(hiddenAnswer(in))
		if strings.Contains(got, "hunter2") || got != want {
			t.Errorf("%q reads\n%s\nwant\n%s", in, got, want)
		}
	}
}

func TestAnswerHidesWhatASecretsNameComesWith(t *testing.T) {
	for in, want := range map[string]string{
		"The API keys are:\n- hunter2-a\n- hunter2-b\n\nKeep them safe": "The API keys are:\n--\n0• <v>\n--\n0• <v>\n--\nKeep them safe",
		"Passwords:\n1. ana: hunter2\n2. leo: hunter2":                  "Passwords:\n--\n01. <v>\n--\n02. <v>",
		"The token is:\n\nhunter2\n\nhunter2":                           "The token is:\n--\n<v>\n--\n<v>",
		"## Password\nhunter2":                                          "<b>Password</b>\n--\n<v>",
		"## Password rules\nLong ones":                                  "<b>Password rules</b>\n--\n<v>",
		"Here is the token you asked for:\n```\nhunter2\n```":           "Here is the token you asked for:\n--\nblock:<v>",
		"Your temporary password is `hunter2`.":                         "Your temporary password is <v>",
		"Your password is hunter2 now":                                  "Your password is <v> <v>",
		"The password is required for admins":                           "The password is <v> <v> <v>",
		"password for ana: hunter2":                                     "password for ana: <v>",
		"password (staging): hunter2":                                   "password (staging): <v>",
		"`API_TOKEN`: hunter2":                                          "<c>API_TOKEN</c>: <v>",
		"run curl --token hunter2 now":                                  "run curl --token <v> now",
		"```\ncurl --token hunter2 -v\n```":                             "block:<v>",
		"```\ntokens:\n  - hunter2\n  - hunter2\nport: 80\n```":         "block:<v>",
		"```\npassword: |\n  hunter2\n  hunter2\n```":                   "block:<v>",
		"user | password\n--- | ---\nana | hunter2":                     "block:<v>",
		"\x1b[1mpassword\x1b[0m: hunter2":                               "password: <v>",
		"max_tokens: 4096":                                              "max_tokens: 4096",
		"```\n```\n**next**":                                            "<b>next</b>",
	} {
		got := marks(hiddenAnswer(in))
		if strings.Contains(got, "hunter2") || got != want {
			t.Errorf("%q reads\n%s\nwant\n%s", in, got, want)
		}
	}
}

func TestAnswerHidesEveryValueOnceASecretIsNamed(t *testing.T) {
	const value = "hunter2"
	values := []string{value, "supersecret", "sunshine", "moonlight", "ABCDE", "123", "correct.horse"}
	for _, in := range []string{
		"Log in with password " + value, "Use `" + value + "` as the password", "**Password**\n\n```\n" + value + "\n```",
		"Password — " + value, "Password -> " + value, "Password (" + value + ")", "- Password\n  - " + value, "Your password is\n" + value,
		"## Password for ana\n" + value, "Here is your token.\n\n```\n" + value + "\n```", "La contraseña es " + value,
		"Tokens:\n\nFor staging:\n```\n" + value + "\n```\nFor production:\n```\n" + value + "\n```",
		"```\n# the private key\n" + value + "\n```", "`aws configure set aws_secret_access_key " + value + "`",
		"The admin password is `supersecret`", "The admin password is supersecret", "Use `supersecret` as the password",
		"| Parameter | Value |\n|---|---|\n| /prod/api/key | supersecret |", "| Name | Value |\n|---|---|\n| API / key | sunshine |",
		"Your input_token is sunshine", "The password for ana is sunshine", "The passwords are now moonlight and sunshine",
		"token ABCDE", "otp 123", "password correct.horse.battery",
		"> | user | password |\n> | ana | " + value + " |", "> The tokens:\n> - " + value,
		"Tokens:\n\nFor staging:\n- " + value + "\n\nFor production:\n- " + value,
	} {
		for _, s := range []Session{{Request: "Go on", Answer: in}, {Request: in, Answer: "Done"}} {
			request, answer := s.read()
			if got := marks(request) + marks(answer) + s.Asked(); slices.ContainsFunc(values, func(v string) bool { return strings.Contains(got, v) }) {
				t.Errorf("%q reads\n%s", in, got)
			}
		}
	}
	if _, answer := (Session{Request: "Create an API token", Answer: "Done: `" + value + "`, 3 uses"}).read(); marks(answer) != "Done: <v>, 3 uses" {
		t.Errorf("a secret only the request names reads %q", marks(answer))
	}
	for _, in := range []string{"I found **14 exports** (212 MB) in `reports/`, see 2025-annual.csv", "Set `max_tokens` to 4096"} {
		if got := marks(hiddenAnswer(in)); strings.Contains(got, "<v>") {
			t.Errorf("nothing secret, yet it reads %q", got)
		}
	}
	if got := marks(hiddenAnswer("The password is sunshine\n\nTokens:\n- moonlight")); strings.Contains(got, "sunshine") || strings.Contains(got, "moonlight") {
		t.Errorf("ordinary words given as values read %q", got)
	}
}

func TestRequestIsReadWithoutItsMarks(t *testing.T) {
	for in, want := range map[string]string{
		"Create the keys,\n`API_TOKEN`: hunter2": "Create the keys, API_TOKEN: " + redacted,
		"**password**: hunter2":                  "password: " + redacted,
		"Clean up the *old* exports":             "Clean up the old exports",
	} {
		if got := (Session{Request: in}).Asked(); got != want {
			t.Errorf("%q is asked as %q, want %q", in, got, want)
		}
	}
}
