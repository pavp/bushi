package taskdoc

import (
	"slices"
	"testing"
)

func TestASliceRowCarriesItsOwnForecast(t *testing.T) {
	src := []byte("---\ntask: x\nbudget: 400\nslices:\n  - 1 a T1 aaaaaaa 100-200\n  - 2 b T2 300-450 bbbbbbb budget=600\n  - 3 c T3 50-80\n  - 4 d T4 cccccc1\n---\n")
	want := []SliceRow{
		{Number: 1, Name: "a", Start: "aaaaaaa", Forecast: "100-200"},
		{Number: 2, Name: "b", Start: "bbbbbbb", Forecast: "300-450", Budget: "600"},
		{Number: 3, Name: "c", Forecast: "50-80"},
		{Number: 4, Name: "d", Start: "cccccc1"},
	}
	if rows := SliceRows(src); !slices.Equal(rows, want) {
		t.Fatalf("SliceRows = %+v, want %+v", rows, want)
	}
	if got, want := SliceTaskOrder(src), []string{"T1", "T2", "T3", "T4"}; !slices.Equal(got, want) {
		t.Errorf("SliceTaskOrder = %v, want %v", got, want)
	}
}

func TestCheckAcceptsEveryRowTheParserReadsWithAForecast(t *testing.T) {
	for _, row := range []string{
		"  - 2 rules T2,T3 1a2b3c4 100-200",
		"  - 2 rules T2,T3 100-200 1a2b3c4",
		"  - 2 rules T2,T3 100-200",
		"  - 2 rules T2,T3 100-100 budget=600",
		"  - 2 rules T2,T3 1a2b3c4 100-200 budget=exception",
		"  - 2 rules T2,T3 100-200 1a2b3c4 budget=600",
	} {
		src := withRow2(row)
		if r := Check("demo", src); len(r.Errors) != 0 {
			t.Errorf("%q: errors %v", row, r.Errors)
		}
		rows := SliceRows(src)
		if len(rows) != 2 || rows[1].Forecast == "" {
			t.Errorf("%q: SliceRows = %+v, want slice 2 with its forecast", row, rows)
		}
	}
}

func TestCheckRejectsAMalformedSliceForecast(t *testing.T) {
	for _, tt := range []struct{ name, row, want string }{
		{"inverted", "  - 2 rules T2,T3 1a2b3c4 300-100", `slice forecast "300-100"`},
		{"inverted alone", "  - 2 rules T2,T3 300-100", `slice forecast "300-100"`},
		{"two ranges", "  - 2 rules T2,T3 100-200 300-400", `ends with "300-400"`},
		{"after the budget", "  - 2 rules T2,T3 budget=600 100-200", `ends with "100-200"`},
		{"open range", "  - 2 rules T2,T3 1a2b3c4 100-", `ends with "100-"`},
		{"seven fields", "  - 2 rules T2,T3 1a2b3c4 100-200 budget=600 x", "has 7 fields"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertError(t, Check("demo", withRow2(tt.row)), 14, tt.want)
		})
	}
}

func TestTheRowGrammarNamesTheForecast(t *testing.T) {
	assertError(t, Check("demo", withRow2("  - 2 rules T2,T3 1a2b3c4 100-200 x y")), 14, "<low>-<high>")
}
