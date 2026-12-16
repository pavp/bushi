package taskdoc

import (
	"strings"
	"testing"
)

// lineOf returns the 1-based line of the first line holding sub.
func lineHolding(t *testing.T, src, sub string) int {
	t.Helper()
	for i, l := range strings.Split(src, "\n") {
		if strings.Contains(l, sub) {
			return i + 1
		}
	}
	t.Fatalf("no line holds %q", sub)
	return 0
}

func TestUnclosedCommentInScaffoldIsAnError(t *testing.T) {
	src := Scaffold{Name: "demo", Branch: "feat/demo", Base: "main", BaseCommit: "b850a76", Test: "go test ./...", Created: "2026-11-28", Budget: "400", BudgetSource: "default"}.Render()
	open := lineHolding(t, src, "<!-- Done when:")
	lines := strings.Split(src, "\n")
	lines[open-1] = strings.TrimSuffix(lines[open-1], " -->")
	if !strings.HasPrefix(lines[open-1], "<!-- Done when:") || strings.HasSuffix(lines[open-1], "-->") {
		t.Fatalf("could not open the comment: %q", lines[open-1])
	}
	r := Check("demo", []byte(strings.Join(lines, "\n")))
	if len(r.Errors) != 1 {
		t.Fatalf("want exactly one error, got %v", r.Errors)
	}
	assertError(t, r, open, "never closes")
	if got := r.Report("demo"); strings.Contains(got, "task: demo") {
		t.Errorf("an unclosed comment is a line error and should not carry the skeleton:\n%s", got)
	}
}

func TestUnclosedCommentErrors(t *testing.T) {
	tests := []struct{ name, old, new, opener string }{
		{"opener alone", "Goal of the demo feature in two lines.", "<!-- Goal of the demo feature in two lines.", "<!-- Goal"},
		{"indented opener", "Goal of the demo feature in two lines.", "   <!-- Goal of the demo feature in two lines.", "<!-- Goal"},
		{"multi-line comment that closes later", "- free notes", "<!-- free\nnotes -->", "<!-- free"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := strings.Replace(validFrontmatter+validBody, tt.old, tt.new, 1)
			assertError(t, Check("demo", []byte(src)), lineHolding(t, src, tt.opener), "never closes")
		})
	}
}

func TestCommentsThatHideNothingPass(t *testing.T) {
	tests := []struct{ name, old, new string }{
		{"one-line comment", "- free notes", "<!-- a hint -->\n- free notes"},
		{"opener inside a fence", "- free notes", "- free notes\n\n```\n<!-- not a comment here\n```"},
		{"mid-line opener", "- free notes", "- free notes about <!-- markers"},
		{"closer without opener", "- free notes", "- free notes -->"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := strings.Replace(validFrontmatter+validBody, tt.old, tt.new, 1)
			if r := Check("demo", []byte(src)); len(r.Errors) != 0 {
				t.Errorf("errors %v", r.Errors)
			}
		})
	}
}
