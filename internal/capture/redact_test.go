package capture

import (
	"strings"
	"testing"
)

const secret = "s3cr3t-9"

// TestHideInTextHidesEveryForm lists where a secret under a secret's name can sit; SECRET stands for its value.
func TestHideInTextHidesEveryForm(t *testing.T) {
	for _, text := range []string{
		// JSON next to other text, one document per line, cut short, or inside a string.
		`{"error":"needs admin","token":"SECRET"}curl: (22) error 403`,
		"{\"a\":1}\n{\"password\":\"SECRET\"}",
		`data: {"access_token":"SECRET","n":1}`,
		`{"a":1,"token":"SECRET`,
		`{"a":{"tokens":["SECRET","SECRET`,
		`{"form":"{\"password\":\"SECRET\"}"}`,
		`{"form":"{\"in\":\"{\\\"password\\\":\\\"SECRET\\\"}\"}"}`,
		`log: {\"password\":\"SECRET\"} end`,
		`tokens=["SECRET"]`,
		`{"/a?token=SECRET":1}`,
		// Encoded names and values.
		"/users?user%5Bpassword%5D=SECRET", "/users?user%255Bpassword%255D=SECRET", "user[password]=SECRET", "password[0]=SECRET",
		"/login?next=%2Fa%3Ftoken%3DSECRET", "/go/https%3A%2F%2Fx.test%2F%3Ftoken%3DSECRET", "/login?next=https://x.test/?token=SECRET",
		`{"next":"https://x.blob/f?sv=1\u0026sig=SECRET"}`, `{"next":"/f?a=1\u0026otp=SECRET"}`, "/f?a=1&amp;auth=SECRET",
		// Values with quotes, separators or spaces.
		"password=it'SECRET", "token=abc;SECRET", "password=my SECRET", `password="SECRET"`, `password="a\"SECRET"`, `realm="x", token="SECRET"`, "password='my SECRET'", "password='it's SECRET'",
		"password: my SECRET", "password: a&SECRET", "password: <SECRET", "a: 1, token: SECRET", `"password" : "SECRET"`, "password => SECRET", "password:\n  SECRET", "error: token=SECRET", `{"password":123, "pwd":"SECRET"}`,
		// Markup.
		"<user><password>SECRET</password></user>", "<password><![CDATA[SECRET]]></password>", `<ns:token a="b">SECRET</ns:token>`,
		`<input type="hidden" name="csrf_token" value="SECRET">`, `<input value='SECRET' name=csrf_token>`, `<meta name="csrf-token" content="SECRET" />`, `<a data-token="SECRET">x</a>`,
		// Credentials in a URL.
		"https://ana:SECRET@x.test/a", `{"git":"https://SECRET@x.test/a"}`, "postgres://ana:SE@SECRET@db/x",
	} {
		got := hideInText(strings.ReplaceAll(text, "SECRET", secret))
		if strings.Contains(got, secret) || !strings.Contains(got, redacted) {
			t.Errorf("%s is drawn as %s", text, got)
		}
	}
	for _, name := range []string{"user_pwd", "userPass", "pass", "passphrase", "otp_code", "auth_key", "accessKey", "session", "bearer", "X-Auth", "X-Access-Key", "X-Session", "X-CSRF", "client-secret"} {
		for _, text := range []string{name + "=" + secret, `{"` + name + `":"` + secret + `"}`} {
			if got := hideInText(text); strings.Contains(got, secret) {
				t.Errorf("%s is drawn as %s", text, got)
			}
		}
		if got := hideInHeader(name + ": " + secret); got != name+": "+redacted {
			t.Errorf("header %s is drawn as %s", name, got)
		}
	}
}

func TestHideInTextKeepsTheRest(t *testing.T) {
	for _, text := range []string{
		"/projects/42?page=2&sort=name#top", "Error: not found", `{"author":"Ana","compass":"n","email":"ana@x.test","n":1.50}`,
		`{"session":{"user":"Ana"},"auth":{"role":"admin"},"max_tokens":100,"password_set":true,"token":null}`,
		`{"text":"\u00e9 & \"x\"","path":"a\/b"}`, `<h1 class="a">Team</h1>`, "max_tokens: 100", "at 10:42, a = b", "/@ana/a%20b", "[1, 2]", "a[0]=1",
	} {
		if got := hideInText(text); got != text {
			t.Errorf("%s became %s", text, got)
		}
	}
	if got, want := hideInText("/cb?token="+secret+"&page=2"), "/cb?token="+redacted+"&page=2"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestRequestNeverShowsCredentials(t *testing.T) {
	for _, line := range []string{"GET https://ana:" + secret + "@x.test/a%zz", "GET https://ana:" + secret + "@x.test"} {
		if r, err := ParseRequest(line); err != nil || strings.Contains(r.Path, secret) || strings.Contains(r.Path, "x.test") {
			t.Errorf("%s: path %q, %v", line, r.Path, err)
		}
	}
	for _, line := range []string{"GET ana:" + secret + "@x.test/a", "GET /a?password=my " + secret} {
		if _, err := ParseRequest(line); err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: error %v, want a refusal that does not repeat it", line, err)
		}
	}
}
