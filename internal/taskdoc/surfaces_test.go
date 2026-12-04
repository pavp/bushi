package taskdoc

import (
	"strings"
	"testing"
)

// withSlices returns the valid two-slice document with a ## Slices section holding lines, placed
// before ## Notes, or after it when late.
func withSlices(late bool, lines ...string) []byte {
	section := "## Slices\n\n" + strings.Join(lines, "\n") + "\n\n"
	body := strings.Replace(validBody, "## Notes\n", section+"## Notes\n", 1)
	if late {
		body = strings.Replace(validBody, "## Log\n", section+"## Log\n", 1)
	}
	return with(validFrontmatter, body)
}

func TestASlicesSectionWithEachSlicesFilesAndForecastValidates(t *testing.T) {
	r := Check("demo", withSlices(false, "- 1 100-200: internal/x/**, cmd/y.go", "- 2 50-80: docs/*.md"))
	if len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Fatalf("errors %v, warnings %v", r.Errors, r.Warnings)
	}
}

func TestADocumentWithoutASlicesSectionStillValidates(t *testing.T) {
	if r := Check("demo", with(validFrontmatter, validBody)); len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
}

func TestASlicesLineThatIsWrongIsRefusedNamingIt(t *testing.T) {
	cases := map[string]string{
		"- 1 200-100: a.go":    "low",
		"- 1 100: a.go":        "<low>-<high>",
		"- 1 1-2:":             "<low>-<high>",
		"- 3 1-2: a.go":        "slice 3",
		"- 1 1-2: /etc/x":      "\"/etc/x\"",
		"- 1 1-2: ~/x":         "\"~/x\"",
		"- 1 1-2: ../x":        "\"../x\"",
		"- 1 1-2: a/../b":      "\"a/../b\"",
		"- 1 1-2: ./a":         "\"./a\"",
		"- 1 1-2: a//b":        "\"a//b\"",
		"- 1 1-2: a/":          "\"a/\"",
		"- 1 1-2: a\\b":        "\"a\\\\b\"",
		"- 1 1-2: a[":          "\"a[\"",
		"- 1 1-2: a.go,, b.go": "\"a.go,\"",
		"- 1 1-2: a.go,b.go":   "\"a.go,b.go\"",
		"- 1 1-2: .bushi/x.md": "\".bushi/x.md\"",
	}
	for line, want := range cases {
		r := Check("demo", withSlices(false, line))
		if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, want) {
			t.Errorf("%s: errors %v, want one naming %s", line, r.Errors, want)
		}
	}
}

func TestASliceHasAtMostOneSlicesLine(t *testing.T) {
	r := Check("demo", withSlices(false, "- 1 1-2: a.go", "- 1 3-4: b.go"))
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "slice 1") || !strings.Contains(r.Errors[0].Text, "one line") {
		t.Fatalf("errors %v, want one saying slice 1 has one line", r.Errors)
	}
}

func TestTheSlicesSectionComesBeforeNotes(t *testing.T) {
	r := Check("demo", withSlices(true, "- 1 1-2: a.go"))
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "out of order") || !strings.Contains(r.Errors[0].Text, "## Slices") {
		t.Fatalf("errors %v, want one saying ## Slices is out of order", r.Errors)
	}
}

func TestAThreadDocumentsSlicesMayNameSlicesOutsideIt(t *testing.T) {
	doc := strings.Replace(string(threadPlan("thread: 2", "3 parse T1 1a2b3c4", "4 rules T2,T3")), "## Notes\n", "## Slices\n\n- 1 1-2: a.go\n- 3 1-2: b.go\n\n## Notes\n", 1)
	if r := Check("demo", []byte(doc)); len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
}

func TestSliceSurfacesReadsEachSlicesLine(t *testing.T) {
	got := SliceSurfaces(withSlices(false, "- 1 100-200: internal/x/**, cmd/y.go", "- 2 50-80: docs/*.md"))
	if len(got) != 2 || got[1].Low != 100 || got[1].High != 200 || len(got[1].Paths) != 2 || got[1].Paths[1] != "cmd/y.go" || got[2].Paths[0] != "docs/*.md" {
		t.Fatalf("got %+v", got)
	}
}
