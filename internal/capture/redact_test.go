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
		`{"otp":["SECRET"]}`, `{"jwt":{"access":"SECRET"}}`, `{"auth":{"key":"SECRET"}}`, `{"sig":[["SECRET"]]}`, `{"session":{"id":"SECRET"}}`,
		`[{"name":"password","value":"SECRET"}]`, `{"value":"SECRET","key":"API_TOKEN"}`, `password=a{"b":"SECRET"}`,
		`log: {\"password\":\"a\\\"SECRET\"} end`,
		// Encoded names and values.
		"/users?user%5Bpassword%5D=SECRET", "/users?user%255Bpassword%255D=SECRET", "user[password]=SECRET", "password[0]=SECRET",
		"/login?next=%2Fa%3Ftoken%3DSECRET", "/go/https%3A%2F%2Fx.test%2F%3Ftoken%3DSECRET", "/login?next=https://x.test/?token=SECRET",
		`{"next":"https://x.blob/f?sv=1\u0026sig=SECRET"}`, `{"next":"/f?a=1\u0026otp=SECRET"}`, "/f?a=1&amp;auth=SECRET",
		// Values with quotes, separators or spaces.
		"password=it'SECRET", "token=abc;SECRET", "password=my SECRET", `password="SECRET"`, `password="a\"SECRET"`, `realm="x", token="SECRET"`, "password='my SECRET'", "password='it's SECRET'",
		`/a?password=a"SECRET`, "/a?password=a<SECRET", "password=<SECRET>", "password=a<b>SECRET", `{"next":"/a?token=a\"SECRET"}`, "API key: SECRET",
		"password: my SECRET", "password: a&SECRET", "password: <SECRET", "a: 1, token: SECRET", `"password" : "SECRET"`, "password => SECRET", "password:\n  SECRET", "error: token=SECRET", `{"password":123, "pwd":"SECRET"}`,
		// Markup.
		"<user><password>SECRET</password></user>", "<password><![CDATA[SECRET]]></password>", `<ns:token a="b">SECRET</ns:token>`,
		`<input type="hidden" name="csrf_token" value="SECRET">`, `<input value='SECRET' name=csrf_token>`, `<meta name="csrf-token" content="SECRET" />`, `<a data-token="SECRET">x</a>`,
		"<tokens><item>a</item><item>SECRET</item></tokens>", "<credentials><user>ana</user><key>SECRET</key></credentials>", "<token><token>a</token>SECRET</token>",
		`<textarea name="token">SECRET</textarea>`, `<param name="password"><b>a</b>SECRET</param>`, `<add key="password" value="SECRET"/>`, `<entry key="password">SECRET</entry>`,
		"<p>password: <b>SECRET</b></p>", `<a href="/a?token=SECRET">x</a>`,
		`<Parameter Name="password" Value="SECRET"/>`, `<input name="password" data-action="input->form#check" value="SECRET">`, `<input name=token value="a>SECRET">`,
		`<credentials>{"user":"a","key":"SECRET"}</credentials>`, `<textarea name="token">["SECRET"]</textarea>`, `<input name="token" hx-vals='{"a":"b"}' value="SECRET">`,
		"<dl><dt>token</dt><dd>SECRET</dd></dl>", "<b>API key</b>: SECRET", "<password>\nSECRET\n</password>", `{"html":"<input name=\"password\" value=\"SECRET\">"}`,
		`{"name":"password","value":["SECRET"]}`, `{"key":"password","value":{"a":"SECRET"}}`, `password={"a":"b"}SECRET`,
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
		`[{"name":"plan","value":"pro"}]`, `<ul><li id="a">Ana</li></ul>`, `{"max_tokens":100,"password_set":true,"token":null}`,
		`{"text":"\u00e9 & \"x\"","path":"a\/b"}`, `<h1 class="a">Team</h1>`, "max_tokens: 100", "at 10:42, a = b", "/@ana/a%20b", "[1, 2]", "a[0]=1",
	} {
		if got := hideInText(text); got != text {
			t.Errorf("%s became %s", text, got)
		}
	}
	for text, want := range map[string]string{
		"/cb?token=SECRET&page=2":                      "/cb?token=HIDDEN&page=2",
		"<u><password>SECRET</password><n>Ana</n></u>": "HIDDEN",
		"tokens: {\"a\":\"SECRET\"} b\nname: Ana":      "tokens: HIDDEN\nname: Ana",
	} {
		if got := strings.ReplaceAll(hideInText(strings.ReplaceAll(text, "SECRET", secret)), redacted, "HIDDEN"); got != want {
			t.Errorf("%s became %s, want %s", text, got, want)
		}
	}
}

func TestRequestNeverShowsCredentials(t *testing.T) {
	for _, line := range []string{"GET https://ana:" + secret + "@x.test/a%zz", "GET https://ana:" + secret + "@x.test", "GET https://ana:a#" + secret + "@x.test/a", "GET https://ana:a/" + secret + "@x.test/a"} {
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

// spanishNames are the names of a password in Spanish and a PIN, as a field, a header or a sentence gives them.
var spanishNames = []string{"clave", "Clave", "claves", "clave_api", "claveAcceso", "nuevaClave", "usuario-clave", "pin", "PIN", "pins", "PINs", "userPin", "pin_code", "PINCode", "contraseña", "contrasena", "CONTRASEÑA", "contrasen\u0303a", "nuevaContraseña", "contrase%C3%B1a", `contrase\u00f1a`}

func TestClaveAndPINNameASecret(t *testing.T) {
	for _, name := range spanishNames {
		for _, text := range []string{name + "=" + secret, name + ": " + secret, `{"` + name + `":"` + secret + `"}`, `{"a":1,"` + name + `":"` + secret, `{"` + name + `":{"a":["` + secret + `"]}}`,
			"/a?" + name + "=" + secret + "&b=1", "<" + name + ">" + secret + "</" + name + ">", `<input name="` + name + `" value="` + secret + `">`} {
			if got := hideInText(text); strings.Contains(got, secret) || !strings.Contains(got, redacted) {
				t.Errorf("%s is drawn as %s", text, got)
			}
		}
		if got := hideInHeader(name + ": " + secret); got != name+": "+redacted {
			t.Errorf("header %s is drawn as %s", name, got)
		}
	}
	for _, text := range []string{`{"pin":1234}`, "<p>contrase&ntilde;a <b>1234</b></p>", "roles clave: 1234", "La palabra. Clave: 1234"} {
		if got := hideInText(text); strings.Contains(got, "1234") {
			t.Errorf("%s is drawn as %s", text, got)
		}
	}
	for _, in := range []string{"La clave es sunshine", "Tu clave de acceso es sunshine", "Usa sunshine1 como clave", "Your PIN is sunshine", "El PIN: sunshine", "Entra con clave `sunshine`", "- Clave\n  - sunshine"} {
		if got := marks(hiddenAnswer(in)); strings.Contains(got, "sunshine") {
			t.Errorf("%q reads %q", in, got)
		}
	}
	for _, row := range [][]string{{"clave", "sunshine"}, {"user_pin", "sunshine"}, {"contraseña", "sunshine"}} {
		if got := (Table{[]string{"name", "value"}, [][]string{row}}).shown().Rows[0]; got[0] != row[0] || got[1] != redacted {
			t.Errorf("the row %q is drawn as %q", row, got)
		}
	}
	if got := (Table{[]string{"id", "clave", "pin"}, [][]string{{"1", "sunshine", "1234"}}}).shown().Rows[0]; got[0] != "1" || got[1] != redacted || got[2] != redacted {
		t.Errorf("a row under secret headers is drawn as %q", got)
	}
}

func TestClaveAndPINInAnotherSenseNameNothing(t *testing.T) {
	for _, text := range []string{
		"Palabra clave: zapatos", `{"palabras_clave":["zapatos"],"palabraClave":"zapatos","clave_primaria":"id","claveForánea":"user_id"}`,
		"<p>El punto clave de la app</p>", "/a?palabra_clave=zapatos", `{"pin":true}`, "enclave: norte", "spin: 3", "mapPin: rojo", `{"pinned":"yes","shipping":"x"}`,
	} {
		if got := hideInText(text); got != text {
			t.Errorf("%s became %s", text, got)
		}
	}
	for _, in := range []string{
		"El punto clave es `cache.go`", "Las palabras clave van en `tags`", "La caché es clave: ver `cache.go`", "La clave primaria es `id`", "La clave foránea es `user_id`",
		"La clave del éxito es `medir`", "La clave es que `medir` cuesta", "Un mapa clave-valor en `store.go`", "Pin the version to `1.2.3`", "We pin react in `package.json`", "You need to pin the version in `go.mod`",
	} {
		if got := marks(hiddenAnswer(in)); strings.Contains(got, "<v>") {
			t.Errorf("nothing secret, yet it reads %q", got)
		}
	}
	if got := marks(hiddenAnswer("La palabra clave es `tags`\n\nLa clave: `sunshine`")); strings.Contains(got, "sunshine") || !strings.Contains(got, "La palabra clave es") {
		t.Errorf("a secret after an ordinary clave reads %q", got)
	}
}
