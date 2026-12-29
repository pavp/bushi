package capture

import (
	"reflect"
	"strings"
	"testing"
)

func parseTable(t *testing.T, saved string) Table {
	t.Helper()
	table, err := ParseTable([]byte(saved))
	if err != nil {
		t.Fatalf("%q: %v", saved, err)
	}
	return table
}

func TestParseTableReadsCSVAndTabs(t *testing.T) {
	want := Table{[]string{"id", "name"}, [][]string{{"1", "Ana, Leo"}, {"2", ""}}}
	for _, saved := range []string{"id,name\n1,\"Ana, Leo\"\n2,\n", "id\tname\r\n1\tAna, Leo\r\n2\t\r\n", string(WithExit([]byte("id,name\n1,\"Ana, Leo\"\n2,\n"), 0))} {
		if got := parseTable(t, saved); !reflect.DeepEqual(got, want) {
			t.Errorf("%q reads %q", saved, got)
		}
	}
	for saved, why := range map[string]string{
		"":                                   "empty",
		" id | name \n----+------\n 1 | Ana": "CSV",
		"+----+\n| id |\n+----+":             "CSV",
		"id,name\n1":                         "row 1",
		string(WithExit([]byte("ERROR: no such table\n"), 1)): "exit 1",
	} {
		if _, err := ParseTable([]byte(saved)); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%q gives %v, want it to say %q", saved, err, why)
		}
	}
}

func TestTableHidesSecrets(t *testing.T) {
	got := parseTable(t, "user,password,max_tokens,key,value,note\nana,hunter2,5,api_token,hunter2,password=hunter2\nleo,,7,theme,dark,NULL").shown()
	want := [][]string{{redacted, redacted, redacted, "api_token", redacted, redacted}, {"leo", "", "7", "theme", "dark", "NULL"}}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Errorf("shows %q, want %q", got.Rows, want)
	}
	if beside := parseTable(t, "user,password,max_tokens,note\nana,hunter2,5,password=hunter2").shown(); !reflect.DeepEqual(beside.Rows, [][]string{{redacted, redacted, redacted, redacted}}) {
		t.Errorf("a row with no key shows %q", beside.Rows)
	}
	if schema := parseTable(t, "column_name,type,default\npassword,text,NULL\ntoken,text,hunter2").shown(); !reflect.DeepEqual(schema.Rows, [][]string{{"password", "text", "NULL"}, {"token", "text", redacted}}) {
		t.Errorf("a schema shows %q", schema.Rows)
	}
}

func TestTablePairMarksOnlyTheRowsThatDiffer(t *testing.T) {
	before := parseTable(t, "column,type\nid,uuid\ndeleted,boolean")
	after := parseTable(t, "column,type\nid,uuid\narchived_at,timestamptz\n"+strings.Repeat("x", 60)+",text")
	b, a, err := NewTablePair("projects", before, after)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(b.marks, map[int]Band{1: Removed}) || !reflect.DeepEqual(a.marks, map[int]Band{1: Added, 2: Added}) || !reflect.DeepEqual(a.cols, b.cols) {
		t.Errorf("marks %v and %v, widths %v and %v", b.marks, a.marks, b.cols, a.cols)
	}
	if b.Count() != "2 columns" || a.Changed() != 2 {
		t.Errorf("before has %s, after %d changed", b.Count(), a.Changed())
	}
	img := b.Render()
	if countIn(img, img.Rect, colorAt(palette.removedTint)) == 0 || countIn(img, img.Rect, colorAt(palette.removed)) == 0 {
		t.Error("the removed row is not marked")
	}
	if img = a.Render(); countIn(img, img.Rect, colorAt(palette.addedTint)) == 0 || countIn(img, img.Rect, colorAt(palette.removedTint)) != 0 {
		t.Error("the added rows are not marked green alone")
	}
	if c := img.NRGBAAt(marginPx*scale, img.Rect.Max.Y-marginPx*scale-1); c.A == 255 {
		t.Errorf("a marked last row fills the window's round corner with %v", c)
	}
	if b, a, _ = NewTablePair("users", parseTable(t, "id,password\n1,old\n2,same"), parseTable(t, "id,password\n1,new\n2,same")); b.Changed() != 1 || a.Changed() != 1 {
		t.Error("a changed secret leaves its row unmarked")
	}
}

func TestTableFitsItsWindow(t *testing.T) {
	long := strings.Repeat("a long value ", 20)
	short, err := NewTableCard("notes", parseTable(t, "id,note,other\n1,short,x"))
	if err != nil {
		t.Fatal(err)
	}
	wide, err := NewTableCard("notes", parseTable(t, "id,note,other\n1,"+long+",x"))
	if err != nil {
		t.Fatal(err)
	}
	if s, w := short.Render().Rect, wide.Render().Rect; s.Dx() != w.Dx() || w.Dy() < s.Dy()+4*scale*fontSize {
		t.Errorf("a long value gives %v, a short one %v: it is to wrap at the same width", w, s)
	}
	cell := newLayout(Card{}).cellW
	total := 0
	for _, c := range wide.cols {
		total += c*cell + 2*padPx*scale
	}
	if total > windowWidth() || short.Count() != "1 row" {
		t.Errorf("columns %v take %d of %d", wide.cols, total, windowWidth())
	}
	if _, err := NewTableCard("wide", parseTable(t, strings.Repeat("a,", 30)+"b")); err == nil || !strings.Contains(err.Error(), "31 columns and 9 fit") {
		t.Errorf("31 columns give %v", err)
	}
	if none, err := NewTableCard("none", parseTable(t, "id,name")); err != nil || none.Count() != "0 rows" || none.Render() == nil {
		t.Errorf("a table with no rows gives %v", err)
	}
}

func TestTableHidesWhatStandsBesideASecretsName(t *testing.T) {
	for in, want := range map[string]string{
		"name,value\nAPI key,hunter2\nadmin password,hunter2":      "API key|<v>\nadmin password|<v>",
		"configKey,configValue\napiToken,hunter2\ntheme,dark":      "apiToken|<v>\ntheme|dark",
		"name,setting\nssl_passphrase,hunter2":                     "ssl_passphrase|<v>",
		"id,key,content\n7,api_token,hunter2-token":                "7|api_token|<v>",
		"field,before,after\nsecret,hunter2,hunter2":               "secret|<v>|<v>",
		"key,previous,current_value\njwt,hunter2,hunter2":          "jwt|<v>|<v>",
		"setting,value\napi_token,hunter2":                         "api_token|<v>",
		"data,value\napi_token,hunter2":                            "api_token|<v>",
		"key,value\nauth:token,hunter2":                            "auth:<v>|<v>",
		"key,value\n/prod/api/key,hunter2":                         "/prod/api/key|<v>",
		"key,value\nPassword for the admin user,hunter2":           "Password for the admin user|<v>",
		"data,key\nsupersecret,api_token":                          "<v>|<v>",
		"current,key\nhunter2,api_token":                           "<v>|api_token",
		"value,key\nhunter2-token,api_token":                       "<v>|api_token",
		"column_name,data_type,nullable\npassword_hash,text,no":    "password_hash|text|no",
		"id,note\n1,the admin password for staging is hunter2 now": "1|<v>",
	} {
		var rows []string
		for _, r := range parseTable(t, in).shown().Rows {
			rows = append(rows, strings.ReplaceAll(strings.Join(r, "|"), redacted, "<v>"))
		}
		if got := strings.Join(rows, "\n"); got != want {
			t.Errorf("%q shows\n%s\nwant\n%s", in, got, want)
		}
	}
	if _, err := ParseTable([]byte("key|value\napi_token|hunter2")); err == nil {
		t.Error("values joined by a pipe are read as one column")
	}
}
