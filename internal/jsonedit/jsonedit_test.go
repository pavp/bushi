package jsonedit

import (
	"errors"
	"testing"
)

const settings = `{
  "theme": "dark",
  "env": {
    "A": "1"
  }
}
`

func TestSet(t *testing.T) {
	tests := []struct {
		name  string
		doc   string
		path  []string
		value string
		want  string
	}{
		{"replaces a value and keeps every other byte", settings, []string{"theme"}, `"light"`,
			"{\n  \"theme\": \"light\",\n  \"env\": {\n    \"A\": \"1\"\n  }\n}\n"},
		{"adds a member after the last one with the sibling indent", settings, []string{"outputStyle"}, `"bushi"`,
			"{\n  \"theme\": \"dark\",\n  \"env\": {\n    \"A\": \"1\"\n  },\n  \"outputStyle\": \"bushi\"\n}\n"},
		{"adds a nested member inside an existing object", settings, []string{"env", "B"}, `"2"`,
			"{\n  \"theme\": \"dark\",\n  \"env\": {\n    \"A\": \"1\",\n    \"B\": \"2\"\n  }\n}\n"},
		{"creates missing objects on the way, indented", `{"a": 1}`, []string{"hooks", "SessionStart"}, `[]`,
			`{"a": 1,"hooks": {"SessionStart":[]}}`},
		{"fills an empty object on new lines", "{}\n", []string{"outputStyle"}, `"bushi"`,
			"{\n  \"outputStyle\": \"bushi\"\n}\n"},
		{"creates a document from an empty file", "", []string{"outputStyle"}, `"bushi"`,
			"{\n  \"outputStyle\": \"bushi\"\n}\n"},
		{"indents a multi-line value at its depth", settings, []string{"hooks"}, `{"Stop":[1]}`,
			"{\n  \"theme\": \"dark\",\n  \"env\": {\n    \"A\": \"1\"\n  },\n  \"hooks\": {\n    \"Stop\": [\n      1\n    ]\n  }\n}\n"},
		{"keeps tab indentation", "{\n\t\"a\": 1\n}", []string{"b"}, `2`, "{\n\t\"a\": 1,\n\t\"b\": 2\n}"},
		{"matches keys with escapes", `{"a\"b": 1}`, []string{"a\"b"}, `2`, `{"a\"b": 2}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Set([]byte(tt.doc), tt.path, []byte(tt.value))
			if err != nil {
				t.Fatalf("Set: %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestDelete(t *testing.T) {
	tests := []struct {
		name  string
		doc   string
		path  []string
		want  string
		found bool
	}{
		{"removes a middle member with its comma", `{"a": 1, "b": 2, "c": 3}`, []string{"b"}, `{"a": 1, "c": 3}`, true},
		{"removes the last member and the comma before it", settings, []string{"env"}, "{\n  \"theme\": \"dark\"\n}\n", true},
		{"leaves an empty object when the only member goes", `{"env": {"A": "1"}}`, []string{"env", "A"}, `{"env": {}}`, true},
		{"reports a missing member and returns the document unchanged", settings, []string{"nope"}, settings, false},
		{"reports a missing parent", settings, []string{"x", "y"}, settings, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found, err := Delete([]byte(tt.doc), tt.path)
			if err != nil {
				t.Fatalf("Delete: %v", err)
			}
			if found != tt.found {
				t.Errorf("found = %v, want %v", found, tt.found)
			}
			if string(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestArrays(t *testing.T) {
	doc := []byte("{\n  \"ask\": [\n    \"Bash(git push *)\"\n  ]\n}\n")
	got, err := Append(doc, []string{"ask"}, []byte(`"Bash(ssh *)"`))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"ask\": [\n    \"Bash(git push *)\",\n    \"Bash(ssh *)\"\n  ]\n}\n"
	if string(got) != want {
		t.Fatalf("Append got\n%s\nwant\n%s", got, want)
	}
	back, err := DeleteAt(got, []string{"ask"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != string(doc) {
		t.Errorf("DeleteAt did not restore the document:\n%s", back)
	}
	created, err := Append([]byte("{}"), []string{"hooks", "Stop"}, []byte(`{"x": 1}`))
	if err != nil {
		t.Fatal(err)
	}
	if v, ok, _ := Get(created, []string{"hooks", "Stop"}); !ok || string(v) != "[\n      {\n        \"x\": 1\n      }\n    ]" {
		t.Errorf("Append on a missing array: got %q", v)
	}
	if _, err := DeleteAt(doc, []string{"ask"}, 5); err == nil {
		t.Error("DeleteAt accepted an out-of-range index")
	}
}

func TestGet(t *testing.T) {
	v, ok, err := Get([]byte(settings), []string{"env", "A"})
	if err != nil || !ok || string(v) != `"1"` {
		t.Errorf("Get = %q, %v, %v", v, ok, err)
	}
	if _, ok, _ := Get([]byte(settings), []string{"env", "Z"}); ok {
		t.Error("Get found a missing member")
	}
}

func TestErrors(t *testing.T) {
	if _, err := Set([]byte(`{"a": `), []string{"a"}, []byte("1")); !errors.Is(err, ErrMalformed) {
		t.Errorf("malformed document: err = %v, want ErrMalformed", err)
	}
	if _, err := Set([]byte(`{}`), []string{"a"}, []byte("{")); !errors.Is(err, ErrMalformed) {
		t.Errorf("malformed value: err = %v, want ErrMalformed", err)
	}
	if _, err := Set([]byte(settings), []string{"theme", "x"}, []byte("1")); err == nil {
		t.Error("Set through a string value did not fail")
	}
	if _, err := Append([]byte(settings), []string{"theme"}, []byte("1")); err == nil {
		t.Error("Append to a non-array did not fail")
	}
}
