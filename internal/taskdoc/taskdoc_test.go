package taskdoc

import (
	"strings"
	"testing"
)

const validFrontmatter = `---
task: demo
branch: feat/demo
base: main
base-commit: b850a76
test: go test ./...
created: 2026-11-28
budget: 400
budget-source: default
forecast: 300-500
delivery: chain
slices:
  - 1 parse T1 100-200
  - 2 rules T2,T3 1a2b3c4
---
`

const validBody = `
Goal of the demo feature in two lines.

## Specs

- S1 [test]: "the user's words"

## Scope

- In: S1.

## Tasks

- [ ] T1 S1 parse: parse the document. Route: inline.

## Notes

### Forecast basis

- free notes

## Log

- L1 2026-11-28 user: "the user's words"
`

func with(fm, body string) []byte { return []byte(fm + body) }

func TestValidDocumentHasNoFindings(t *testing.T) {
	r := Check("demo", with(validFrontmatter, validBody))
	if len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Fatalf("errors %v, warnings %v", r.Errors, r.Warnings)
	}
}

func TestUnfilledFrontmatterPasses(t *testing.T) {
	fm := strings.NewReplacer("forecast: 300-500", "forecast:", "delivery: chain", "delivery:", "  - 1 parse T1 100-200\n  - 2 rules T2,T3 1a2b3c4\n", "").Replace(validFrontmatter)
	if r := Check("demo", with(fm, validBody)); len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
}

func TestFrontmatterErrors(t *testing.T) {
	tests := []struct {
		name, old, new string
		line           int
		want           string
	}{
		{"missing key", "test: go test ./...\n", "", 1, "keys, in this order, are task, branch, base, base-commit, test,"},
		{"keys out of order", "branch: feat/demo\nbase: main\n", "base: main\nbranch: feat/demo\n", 3, "keys, in this order"},
		{"unknown key", "test: go test ./...\n", "test: go test ./...\nstatus: done\n", 7, "status"},
		{"task differs from the file name", "task: demo", "task: other", 2, "file name"},
		{"base-commit not a sha", "base-commit: b850a76", "base-commit: pending", 5, "base-commit"},
		{"created not a date", "created: 2026-11-28", "created: today", 7, "YYYY-MM-DD"},
		{"budget not a number", "budget: 400", "budget: big", 8, "exception"},
		{"budget-source unknown", "budget-source: default", "budget-source: config", 9, "default or user"},
		{"forecast not a range", "forecast: 300-500", "forecast: about 400", 10, "low-high"},
		{"forecast reversed", "forecast: 300-500", "forecast: 500-300", 10, "low-high"},
		{"delivery unknown", "delivery: chain", "delivery: one pr", 11, "stacked or chain"},
		{"slice row placeholder", "  - 2 rules T2,T3 1a2b3c4", "  - 2 rules T2,T3 pending", 14, "omit the start sha"},
		{"slice numbers skip", "  - 2 rules", "  - 3 rules", 14, "numbered 1, 2, 3"},
		{"slice tasks malformed", "  - 1 parse T1", "  - 1 parse task1", 13, "T1,T2"},
		{"no closing fence", "---\n\nGoal", "\nGoal", 1, "closing ---"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := strings.Replace(validFrontmatter+validBody, tt.old, tt.new, 1)
			if src == validFrontmatter+validBody {
				t.Fatalf("replacement %q not found", tt.old)
			}
			assertError(t, Check("demo", []byte(src)), tt.line, tt.want)
		})
	}
}

func TestAThreadLineIsAnUnknownKey(t *testing.T) {
	src := strings.Replace(validFrontmatter, "slices:\n", "thread: 2\nslices:\n", 1) + validBody
	r := Check("demo", []byte(src))
	if len(r.Errors) != 1 {
		t.Fatalf("errors %v, want one unknown-key error", r.Errors)
	}
	assertError(t, r, 12, `unknown frontmatter key "thread"`)
}

func TestNoFrontmatter(t *testing.T) {
	assertError(t, Check("demo", []byte(validBody)), 1, "must start with a --- frontmatter")
}

func TestBudgetException(t *testing.T) {
	src := strings.Replace(validFrontmatter, "budget: 400", "budget: exception", 1) + validBody
	if r := Check("demo", []byte(src)); len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
}

func TestEveryFindingNamesALine(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "created: 2026-11-28", "created: today", 1)
	for _, f := range Check("demo", []byte(src)).Errors {
		if !strings.HasPrefix(f.String(), "line ") {
			t.Errorf("finding %q does not start with its line", f.String())
		}
	}
}

func TestUnfilledScaffoldOnlyWarns(t *testing.T) {
	fm := strings.NewReplacer("forecast: 300-500", "forecast:", "delivery: chain", "delivery:", "  - 1 parse T1 100-200\n  - 2 rules T2,T3 1a2b3c4\n", "").Replace(validFrontmatter)
	body := "\n## Specs\n\n## Scope\n\n## Tasks\n\n## Notes\n\n## Log\n"
	r := Check("demo", with(fm, body))
	if len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
	joined := texts(r.Warnings)
	for _, want := range []string{"goal", "## Specs", "## Scope", "## Tasks", "## Log"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings %q lack %q", joined, want)
		}
	}
	if strings.Contains(joined, "## Notes") {
		t.Errorf("an empty ## Notes must not warn: %q", joined)
	}
}

func TestSectionErrors(t *testing.T) {
	tests := []struct {
		name, old, new string
		want           string
	}{
		{"unknown section", "## Notes\n", "## Status\n\ndone\n\n## Notes\n", "move it under ## Notes as ###"},
		{"missing section", "## Scope\n\n- In: S1.\n\n", "", "## Scope"},
		{"sections out of order", "## Scope\n\n- In: S1.\n\n## Tasks\n", "## Tasks\n\n## Scope\n\n- In: S1.\n", "in this order: ## Specs, ## Scope, ## Tasks, ## Notes, ## Log"},
		{"duplicate section", "## Log\n", "## Specs\n\n## Log\n", "once"},
		{"subsection outside notes", "## Scope\n", "## Scope\n\n### Detail\n", "only inside ## Notes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := strings.Replace(validFrontmatter+validBody, tt.old, tt.new, 1)
			if src == validFrontmatter+validBody {
				t.Fatalf("replacement %q not found", tt.old)
			}
			r := Check("demo", []byte(src))
			if !strings.Contains(texts(r.Errors), tt.want) {
				t.Errorf("errors %q lack %q", texts(r.Errors), tt.want)
			}
		})
	}
}

func TestHeadingsInsideFencesAreText(t *testing.T) {
	body := strings.Replace(validBody, "- free notes", "```\n## Not a section\n```", 1)
	if r := Check("demo", with(validFrontmatter, body)); len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
}

func assertError(t *testing.T, r Result, line int, want string) {
	t.Helper()
	for _, f := range r.Errors {
		if f.Line == line && strings.Contains(f.Text, want) {
			return
		}
	}
	t.Errorf("no error at line %d containing %q; errors: %v", line, want, r.Errors)
}

func texts(fs []Finding) string {
	var b strings.Builder
	for _, f := range fs {
		b.WriteString(f.String() + "\n")
	}
	return b.String()
}
