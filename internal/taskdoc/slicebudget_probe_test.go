package taskdoc

import (
	"fmt"
	"strings"
	"testing"
)

func withRow2(row string) []byte {
	return []byte(strings.Replace(validFrontmatter, "  - 2 rules T2,T3 1a2b3c4", row, 1) + validBody)
}

func TestCheckRejectsAMiscasedOrMalformedSliceBudget(t *testing.T) {
	for row, want := range map[string]string{
		"  - 2 rules T2,T3 1a2b3c4 Budget=600":       `ends with "Budget=600"`,
		"  - 2 rules T2,T3 1a2b3c4 budget=Exception": `slice budget "budget=Exception" is invalid`,
		"  - 2 rules T2,T3 1a2b3c4 budget=-3":        `slice budget "budget=-3" is invalid`,
		"  - 2 rules T2,T3 1a2b3c4 budget=1e3":       `slice budget "budget=1e3" is invalid`,
	} {
		assertError(t, Check("demo", withRow2(row)), 14, want)
	}
}

func TestARowWithoutABudgetParsesAsBefore(t *testing.T) {
	for _, tt := range []struct {
		row, rows, tasks, err string
	}{
		{"  - 2 rules T2,T3 1a2b3c4", "[1/parse/ 2/rules/1a2b3c4]", "[[T1] [T2 T3]]", ""},
		{"  - 2 rules T2,T3", "[1/parse/ 2/rules/]", "[[T1] [T2 T3]]", ""},
		{"  - 2 rules T2,T3 notasha", "[1/parse/ 2/rules/]", "[[T1] [T2 T3]]", `slice start sha "notasha" is not a commit sha`},
		{"  - 2 rules T2,T3 budget", "[1/parse/ 2/rules/]", "[[T1] [T2 T3]]", `slice start sha "budget" is not a commit sha`},
		{"  - 2 rules", "[1/parse/]", "[[T1]]", "has 2 fields"},
		{"  - 2 rules T2,T3 1a2b3c4 junk", "[1/parse/ 2/rules/1a2b3c4]", "[[T1] [T2 T3]]", `ends with "junk"`},
		{"  - 2 rules T2,T3 1a2b3c4 Budget=600", "[1/parse/ 2/rules/1a2b3c4]", "[[T1] [T2 T3]]", `ends with "Budget=600"`},
		{"  - 2 rules T2,T3 1a2b3c4 budget=600 junk", "[1/parse/ 2/rules/1a2b3c4]", "[[T1] [T2 T3]]", "has 6 fields"},
		{"  - 2 rules T2,T3 budget=5 1a2b3c4", "[1/parse/ 2/rules/1a2b3c4]", "[[T1] [T2 T3]]", `ends with "1a2b3c4"`},
	} {
		src := withRow2(tt.row)
		var rows []string
		for _, r := range SliceRows(src) {
			rows = append(rows, fmt.Sprintf("%d/%s/%s", r.Number, r.Name, r.Start))
			if r.Budget != "" {
				t.Errorf("%q: slice %d has budget %q", tt.row, r.Number, r.Budget)
			}
		}
		if got := fmt.Sprint(rows); got != tt.rows {
			t.Errorf("%q: SliceRows = %s, want %s", tt.row, got, tt.rows)
		}
		if got := fmt.Sprint(SliceTasks(src)); got != tt.tasks {
			t.Errorf("%q: SliceTasks = %s, want %s", tt.row, got, tt.tasks)
		}
		r := Check("demo", src)
		if tt.err == "" {
			if len(r.Errors) != 0 {
				t.Errorf("%q: errors %v", tt.row, r.Errors)
			}
			continue
		}
		assertError(t, r, 14, tt.err)
	}
}
