package taskdoc

import (
	"strings"
	"testing"
)

func filledScaffold() string {
	return Scaffold{Name: "demo", Branch: "feat/demo", Base: "main", BaseCommit: "abcdef1", Test: "go test ./...", Created: "2026-12-07", Budget: "400", BudgetSource: "default"}.Render()
}

func TestScaffoldStatesTheGoalAndOneSpecShape(t *testing.T) {
	src := filledScaffold()
	specs := strings.Index(src, "\n## Specs\n")
	for _, want := range []string{"Why: <the problem today", "Done when: <what the user can do", "no milestone codes"} {
		if i := strings.Index(src, want); i < 0 || i > specs {
			t.Errorf("the goal block before ## Specs lacks %q:\n%s", want, src)
		}
	}
	for _, want := range []string{"- S1 [test]: <the criterion", "  User: \"<their exact words, verbatim", "Assumption: <where it comes from>"} {
		if !strings.Contains(src, want) {
			t.Errorf("the spec shape lacks %q", want)
		}
	}
	if !strings.Contains(src, "user: <the request that started the task, verbatim>; later user entries hold only words no spec quotes") {
		t.Error("the L1 comment still asks for a request the specs repeat")
	}
	if slices, goal := strings.Index(src, "<!-- Slices rows"), strings.Index(src, "<!-- Goal:"); slices < 0 || slices > goal || strings.Index(src, "<!-- substacks:") > goal {
		t.Errorf("the slices and substacks comments do not follow the frontmatter:\n%s", src)
	}
	if r := Check("demo", []byte(src)); len(r.Errors) != 0 {
		t.Errorf("the scaffold has errors: %v", r.Errors)
	}
}

func TestAMissingGoalAsksForTitleWhyAndDoneWhen(t *testing.T) {
	r := Check("demo", []byte(filledScaffold()))
	if !strings.Contains(texts(r.Warnings), "the goal is missing; write three lines before ## Specs: a title saying what the user gains, Why: the problem today, Done when: what the user can do once it lands") {
		t.Errorf("warnings %v", r.Warnings)
	}
}

func TestANonSpecLineNamesTheSpecShape(t *testing.T) {
	src := strings.Replace(filledScaffold(), "## Specs\n", "## Specs\n\nnot a spec\n", 1)
	r := Check("demo", []byte(src))
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "write each spec as \"- S<n> [test]: <criterion>\", then on an indented line the user's words verbatim (User: \"...\") or Assumption: <where it comes from>") {
		t.Errorf("errors %v", r.Errors)
	}
}
