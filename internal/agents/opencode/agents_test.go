package opencode

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/plan"
)

func agentParts(t *testing.T, got []plan.Desired, name string) (frontmatter, body string) {
	t.Helper()
	for _, d := range got {
		if d.File == filepath.Join("/cfg", "agents", name+".md") {
			if d.ID != "agent."+name {
				t.Errorf("%s has id %q", d.File, d.ID)
			}
			rest, ok := strings.CutPrefix(string(d.Content), "---\n")
			frontmatter, body, found := strings.Cut(rest, "\n---\n\n")
			if !ok || !found {
				t.Fatalf("%s has no frontmatter", name)
			}
			return frontmatter, body
		}
	}
	t.Errorf("Render wrote no agent file for %s", name)
	return "", ""
}

func TestRenderWritesEachAgentAsASubagentWithItsRole(t *testing.T) {
	state := desiredState(t, Adapter{}.Features())
	got := render(t, state)
	const deny = `  - { action: `
	const all = `, resource: "*", effect: deny }`
	for _, a := range state.Agents {
		t.Run(a.Name, func(t *testing.T) {
			front, body := agentParts(t, got, a.Name)
			lines := strings.Split(front, "\n")
			has := func(line string) bool {
				for _, l := range lines {
					if l == line {
						return true
					}
				}
				return false
			}
			for _, want := range []string{"description: " + a.Description, "mode: subagent", "permissions:"} {
				if !has(want) {
					t.Errorf("the frontmatter has no line %q:\n%s", want, front)
				}
			}
			if body != a.Body {
				t.Error("the body differs from the shared agent text")
			}
			if a.Access == content.AccessReview || a.Access == content.AccessCoordinate {
				return
			}
			for _, want := range []string{deny + "subagent" + all, deny + "question" + all} {
				if !has(want) {
					t.Errorf("the frontmatter has no line %q:\n%s", want, front)
				}
			}
			if readOnly := a.Access == content.AccessRead; has(deny+"edit"+all) != readOnly {
				t.Errorf("edit denied = %v, want %v", !readOnly, readOnly)
			}
		})
	}
}

func TestRenderCapsOnlyAnAgentWithATurnLimit(t *testing.T) {
	got := render(t, desiredState(t, Adapter{}.Features()))
	if front, _ := agentParts(t, got, "bushi-explorer"); !strings.Contains(front, "\nsteps: ") {
		t.Errorf("the explorer has no step limit:\n%s", front)
	}
	if front, _ := agentParts(t, got, "bushi-writer"); strings.Contains(front, "steps") {
		t.Errorf("the writer has a step limit:\n%s", front)
	}
}

// The last matching rule wins and an agent's rules come after the user's, so a rule here on what the reviewer may use
// would undo the user's own.
func TestTheReviewerLaunchesOnlyItsLensesAndCannotEdit(t *testing.T) {
	front, _ := agentParts(t, render(t, desiredState(t, Adapter{}.Features())), "bushi-reviewer")
	_, got, _ := strings.Cut(front, "permissions:\n")
	var want []string
	for _, action := range []string{"edit", "question", "skill", "execute", "webfetch", "websearch", "subagent"} {
		want = append(want, `  - { action: `+action+`, resource: "*", effect: deny }`)
	}
	want = append(want, `  - { action: subagent, resource: "bushi-review-lens", effect: allow }`)
	if got != strings.Join(want, "\n") {
		t.Errorf("permissions:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}

func TestTheReviewLensLosesToolsByNameAndLeavesTheUsersRulesForTheRest(t *testing.T) {
	front, _ := agentParts(t, render(t, desiredState(t, Adapter{}.Features())), "bushi-review-lens")
	_, got, _ := strings.Cut(front, "permissions:\n")
	var want []string
	for _, action := range []string{"edit", "subagent", "question", "skill", "execute", "webfetch", "websearch"} {
		want = append(want, `  - { action: `+action+`, resource: "*", effect: deny }`)
	}
	if got != strings.Join(want, "\n") {
		t.Errorf("permissions:\n%s\nwant:\n%s", got, strings.Join(want, "\n"))
	}
}
