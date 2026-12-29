package capture

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRequestPanelHidesSecretsInSentences(t *testing.T) {
	const value = "sunshine"
	for _, said := range []string{
		"password is `sunshine`", "Your password is sunshine", "Your temporary password is: sunshine", "Your new password is\nsunshine", "The token — sunshine1", "Use sunshine1 as the password",
		"password hunter2, keep it", "The API key is sunshine", "La contraseña es sunshine", "Tu clave es sunshine", "Your PIN is 1234", "Password changed to sunshine",
		"password is required, now it is sunshine", "The password is not sunshine", "The password is correct sunshine", "Your password is user", "run curl --token sunshine now",
		`The password is "sunshine"`, "Welcome.\nYour password is sunshine.\nBye", "Your token is at sunshine", "Your token is 8 sunshine",
		"password (sunshine)", "password -> sunshine", "Password — sunshine", "Password - sunshine", "Use `sunshine` as the password", "Use 'sunshine' as the password", "Log in with “sunshine” as password", "Here is your token.\n\nsunshine", "Your 'password' → sunshine",
		"Error: the new password\n\nsunshine, keep it", "La clave de acceso → sunshine", "Your password for ana - sunshine", "Your password (sunshine", "Your password is `sunshine", "New password 'sunshine", "The password for ana\nsunshine for now",
		"The PIN that was sent to ana is 4821", "The PIN that you set is 4821", "Your PIN this week is 4821", "PIN all users share: 4821", "We sent you PIN 4821", "we sent you pin 4821", "Your pin the team chose is 4821", "You can PIN 4821", "pin the team chose is 4821", "pin version is 4821", "Tu clave está en uso: sunshine",
		"La contraseña fue cambiada a sunshine", "Contraseña cambiada a sunshine", "Se cambió la contraseña a sunshine", "Clave actualizada por sunshine", "Contraseña restablecida a sunshine", "Password changed from sunshine to moon", "La contraseña fue sunshine",
		"Contraseña actualizada correctamente a sunshine", "Contraseña cambiada exitosamente a sunshine", "Se cambió la contraseña de Carlos a sunshine", "Se ha cambiado la clave del cliente a sunshine", "La contraseña vuelve a ser sunshine", "password sunshine", "Your password for ana sunshine", "The password is secret", "The password you can use today reads sunshine",
		"La contraseña se ha establecido en sunshine", "Contraseña restablecida en sunshine", "Clave reiniciada a sunshine", "Contraseña reemplazada por sunshine", "PIN configurado como sunshine", "Clave fijada en sunshine", "Contraseña puesta a sunshine", "La clave pasó a ser sunshine", "Pon la clave a sunshine",
		"Contraseña cambiada de sunshine a moon", "Password replaced with sunshine", "Password replaced by sunshine", "Password rotated from sunshine", "Pin the app sent you → 4821", "Pin the app sent you - 4821", "Pin the app sent you (4821)", "Pin the user got will be 4821",
		"Password became sunshine", "Password | sunshine", "A senha é sunshine", "Le mot de passe est sunshine", "Das Passwort ist sunshine", "Password [sunshine] is wrong", "Passwords:\n- moon\n- sunshine", "sunshine is your new password", "Hi. sunshine es tu clave",
		"Token not found, use sunshine", "The new password is different: sunshine", "Las contraseñas no coinciden: sunshine", "Contraseñas incorrectas, la nueva es sunshine", "Usuario o contraseña incorrectos, prueba sunshine", "Password found sunshine",
		"Password found\nsunshine for now", "Password found.\n\nsunshine for now", "Token not found\nuse sunshine", "The new password is different\nsunshine for now", "La contraseña no coincide\nsunshine for now", "Las contraseñas no coinciden\nsunshine for now", "Usuario o contraseña incorrectos\nsunshine for now", "Credenciales incorrectas\nsunshine for now",
		"Password created\nsunshine for now", "Password changed successfully.\n\nsunshine for now", "Your token was generated\nuse sunshine", "Password reset email sent\nsunshine for now", "The token is valid\nsunshine for now", "Contraseña restablecida correctamente\nsunshine for now", "Clave cambiada\nsunshine for now",
		"The old password expired, a new one was created\nsunshine for now", "Password created\nsuccessfully\nsunshine for now",
		"Password created\nThe admin password is:\nsunshine for now", "Password changed successfully\nYour new password is below\nsunshine for now", "Contraseña cambiada\nGuarda bien esta contraseña\nsunshine for now", "Token created\nSave this token now\nsunshine for now", "Your password is:\nHere is the password\nsunshine for now",
	} {
		quoted, _ := json.Marshal(said)
		for name, body := range map[string]string{
			"text": said, "JSON": `{"id":7,"message":` + string(quoted) + `}`, "list": `{"errors":[{"detail":` + string(quoted) + `}]}`, "string": string(quoted),
			"lines": "{\"a\":\"b\"}\n{\"message\":" + string(quoted) + "}", "event": `data: {"message":` + string(quoted) + `}`,
		} {
			got := bodyText(parseResponse(t, "HTTP/1.1 200 OK\n\n"+body).Body)
			for _, v := range []string{value, "hunter2", "1234", "4821", "is user"} {
				if strings.Contains(got, v) {
					t.Errorf("%s %q is drawn as %s", name, said, got)
				}
			}
			if strings.Contains(got, redacted+redacted) || strings.Contains(got, redacted+" "+redacted) {
				t.Errorf("%s %q shows how many words it hides: %s", name, said, got)
			}
			if strings.Contains(got, "  "+redacted) {
				t.Errorf("%s %q leaves a gap before what it hides: %s", name, said, got)
			}
			if !strings.Contains(got, redacted) || name == "JSON" && !strings.Contains(got, `"id": 7`) {
				t.Errorf("%s %q is drawn as %s", name, said, got)
			}
		}
	}
	r := parseResponse(t, "HTTP/1.1 400 Password is sunshine\nX-Message: your password is sunshine\nX-Message: sunshine is your password\nWWW-Authenticate: Bearer realm=\"api\", error_description=\"The token is sunshine\"\n\nThe tokens are [\"sunshine\"] and \x1b[1mpassword\x1b[0m \x1b[1mis\x1b[0m sunshine")
	if got := r.Status() + strings.Join(append(r.HeaderLines("x-message"), r.HeaderLines("www-authenticate")...), "") + bodyText(r.Body); strings.Contains(got, value) {
		t.Errorf("drawn as %s", got)
	}
	for _, line := range []string{"GET /a?message=password+is+sunshine&page=2", "GET /a?message=your%20password%20is%20sunshine&page=2", "GET /a?message=la%2520clave%2520es%2520sunshine&page=2"} {
		if q, err := ParseRequest(line); err != nil || strings.Contains(q.Path, value) || !strings.HasSuffix(q.Path, "&page=2") {
			t.Errorf("%s: path %q, %v", line, q.Path, err)
		}
	}
}

func TestAPluralNameOfASecretIsDrawnWhole(t *testing.T) {
	for said, want := range map[string]string{
		"Tus contraseñas son sunshine":   "Tus contraseñas son " + redacted,
		"Contraseñas: sunshine":          "Contraseñas: " + redacted,
		"Contrasen\u0303as: sunshine":    "Contrasen\u0303as: " + redacted,
		"Tus credenciales son sunshine":  "Tus credenciales son " + redacted,
		"As senhas são sunshine":         "As senhas " + redacted,
		"Tus contraseñasunshine cambian": "Tus contraseña " + redacted,
	} {
		if got := hideInMessage(said); got != want {
			t.Errorf("%q is drawn as %q, want %q", said, got, want)
		}
	}
}

// TestRequestPanelDrawsAnyValueAlike gives usual passwords that are also words of ordinary sentences.
func TestRequestPanelDrawsAnyValueAlike(t *testing.T) {
	draw := func(said string) string {
		quoted, _ := json.Marshal(said)
		header, _, _ := strings.Cut(said, "\n")
		r := parseResponse(t, "HTTP/1.1 200 OK\nX-Message: "+header+"\n\n"+`{"message":`+string(quoted)+`}`)
		return strings.Join(r.HeaderLines("x-message"), "") + bodyText(r.Body)
	}
	for _, before := range []string{
		"Your password has been set to ", "Password reset to ", "Contraseña restablecida a ", "Tu contraseña ha sido cambiada a ", "The password for your account is ", "Password for the account: ", "Your password is not ", "Password `", "Password '", "Password changed from ",
		"The token is valid, the password is ", "Your password is:\n", "Use the new password for your account\n",
	} {
		for _, value := range []string{"admin", "secret", "password", "user", "server", "client", "token", "letter", "access", "account", "new", "sunshine for now"} {
			for _, after := range []string{"", ".", " successfully"} {
				if got, want := draw(before+value+after), draw(before+"sunshine"+after); got != want {
					t.Errorf("%q is drawn as %s", before+value+after, got)
				}
			}
		}
	}
}

func TestRequestPanelKeepsSentencesThatHideNothing(t *testing.T) {
	for _, said := range []string{
		"Password is required", "The token is expired.", "Token has expired", "Invalid password", "The token is missing or invalid", "Password must be at least 8 characters long", "Password is required\nEmail is required", "Password is required\nUsername is required", "Passwords do not match\nUsername is taken", "The token is expired\nAsk ana for help", "La contraseña es incorrecta\nPide ayuda a ana", "Password is too short, it needs at least 12 characters",
		"Session is not valid; please log in again", "You need a token to access this resource", "La contraseña es obligatoria", "La clave es incorrecta", "El PIN debe tener al menos 4 dígitos",
		"Deleted project 42 of ana@x.test", "La palabra clave es `zapatos`", "Pin the version to 1.2.3", "max_tokens is 4096",
		"\"password\" is required", "Field 'password' is required", "The \"password\" is required", "The user's token is expired",
		"Password is too common", "password must be longer than or equal to 8 characters", "Password must be between 8 and 64 characters", "Password must be a string", "Token is not valid for this audience", "Missing Authorization header", "La contraseña fue cambiada", "Contraseña actualizada correctamente", "This is your token", "Passwords do not match", "The token has already been used", "Your password will expire in 5 days", "The password and token are required", "The token is not a string", "CSRF token mismatch", "Too many password attempts, try again in 5 minutes", "Your token has been revoked. Contact support.", "Pin all dependencies to v1.2.3", "Token (JWT) is expired", "Password - required", "Password reset email sent",
		"Token not found", "La contraseña no coincide", "Las contraseñas no coinciden", "Usuario o contraseña incorrectos", "Credenciales incorrectas", "The new password must be different from the old password",
	} {
		quoted, _ := json.Marshal(said)
		if got := bodyText(parseResponse(t, "HTTP/1.1 400 Bad Request\n\n{\"error\":"+string(quoted)+"}").Body); got != "{\n  \"error\": "+string(quoted)+"\n}" {
			t.Errorf("%q is drawn as %s", said, got)
		}
		if got := bodyText(parseResponse(t, "HTTP/1.1 400 Bad Request\n\n"+said).Body); got != said {
			t.Errorf("%q is drawn as %q", said, got)
		}
	}
	for _, line := range []string{
		`WWW-Authenticate: Bearer realm="My API", error="invalid_token", error_description="The token is expired"`, "Access-Control-Allow-Headers: Authorization, Content-Type, X-CSRF-Token", "Vary: Cookie, Accept-Encoding",
		"Location: /search?q=reset+password", "X-Message: this is your token",
	} {
		name, _, _ := strings.Cut(line, ":")
		if got := strings.Join(parseResponse(t, "HTTP/1.1 401 Unauthorized\n"+line+"\n\n").HeaderLines(name), "|"); got != line {
			t.Errorf("%s is drawn as %s", line, got)
		}
	}
	if got := bodyText(parseResponse(t, "HTTP/1.1 200 OK\n\n"+`{"code":"TOKEN_EXPIRED","form":"{\"user\": \"ana\", \"password\": \"x1\"}"}`).Body); !strings.Contains(got, "TOKEN_EXPIRED") || !strings.Contains(got, `\"ana\"`) {
		t.Errorf("drawn as %s", got)
	}
}
