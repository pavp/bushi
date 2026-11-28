package content

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"unicode"
)

// startupBudgetEstimate is the user's 7,500 measured start-up tokens (output style, agent and skill descriptions) divided by 1.27,
// rounded up from the measured/estimated ratios 1.235 (2026-11-27) and 1.264 (2026-11-28, skill listing overhead included).
const startupBudgetEstimate = 5900

func TestOutputStyleHasNoUnresolvedTemplate(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "{{") || strings.Contains(got, "}}") {
		t.Errorf("rendered style keeps template syntax:\n%s", got)
	}
}

func TestOutputStyleHasPersonaSection(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(got, "\n## Persona\n"); n != 1 {
		t.Errorf("want one ## Persona section, got %d", n)
	}
}

func TestOutputStyleStatesEachRuleOnce(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	assertEachRuleOnce(t, "output style", got)
}

func assertEachRuleOnce(t *testing.T, name, text string) {
	t.Helper()
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || !strings.ContainsFunc(line, unicode.IsLetter) {
			continue
		}
		if seen[line] {
			t.Errorf("%s states a line twice: %q", name, line)
		}
		seen[line] = true
	}
}

func TestStartupContentFitsTheBudget(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	agents, err := Agents(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	chars := len(got)
	for _, a := range agents {
		chars += len(a.Description)
	}
	for _, s := range skills {
		chars += len(s.Name) + len(s.Description)
	}
	t.Logf("start-up content: about %d estimated tokens", chars/4)
	if tokens := chars / 4; tokens > startupBudgetEstimate {
		t.Errorf("start-up content is about %d estimated tokens, budget %d", tokens, startupBudgetEstimate)
	}
}

func TestTemplatesHaveNoThresholdLiterals(t *testing.T) {
	values := []int{
		DefaultThresholds.InvestigationCalls,
		DefaultThresholds.InvestigationTokensK,
		DefaultThresholds.SequentialLookups,
		DefaultThresholds.ExplorerHandoffTokensK,
		DefaultThresholds.InlineWriteFloorLines,
		DefaultThresholds.SliceBudget,
		DefaultThresholds.ContextBackstopTokensK,
	}
	for _, fsys := range []fs.FS{templates, skillFiles} {
		assertNoThresholdLiterals(t, fsys, values)
	}
}

func assertNoThresholdLiterals(t *testing.T, fsys fs.FS, values []int) {
	t.Helper()
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		for _, v := range values {
			// Small values only count with a unit, so numbered lists such as "item 3" stay legal.
			pattern := `(^|[^0-9A-Za-z])%d(K|\+| calls| lookups| tokens| changed lines| lines)`
			if v >= 10 {
				pattern = `(^|[^0-9A-Za-z])%d([^0-9]|$)`
			}
			literal := regexp.MustCompile(fmt.Sprintf(pattern, v))
			if literal.Match(body) {
				t.Errorf("%s hardcodes threshold %d; render it from Thresholds", path, v)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRenderRejectsUnknownData(t *testing.T) {
	fsys := fstest.MapFS{"templates/x.md.tmpl": {Data: []byte("{{.Thresholds.Missing}}")}}
	if _, err := renderFS(fsys, "x.md.tmpl", DefaultThresholds, Features{}); err == nil {
		t.Error("want an error for an unknown threshold")
	}
}

func TestOutputStyleRoutesToBushiAgentsWithLaunchSections(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	wants := []string{"bushi-explorer", "bushi-writer", "bushi-verifier", "Risk: item N (reason)", "Risk: none"}
	for _, s := range []string{Sections.SkillsToLoad, Sections.EditSurfaces, Sections.Verification, Sections.KnownFailures} {
		wants = append(wants, "`## "+s+"`")
	}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("output style lacks %q", want)
		}
	}
}

func TestOutputStyleListsEveryHighRiskItem(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for i, item := range HighRiskItems {
		if item.Number != i+1 {
			t.Errorf("item %d is numbered %d", i+1, item.Number)
		}
		if line := fmt.Sprintf("  %d. %s\n", item.Number, item.Text); !strings.Contains(got, line) {
			t.Errorf("risk list lacks %q", line)
		}
	}
	for _, item := range []string{"1. data or irreversible effects", "2. security", "3. contracts others consume", "4. concurrency", "5. delivery or environment", "6. no test would catch"} {
		if !strings.Contains(got, item) {
			t.Errorf("risk list lacks %q", item)
		}
	}
}

func TestUnfamiliarBugfixStartsWithAnExplorer(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(style, "Bugfix in an unfamiliar flow: an explorer maps it, you fix inline") {
		t.Error("output style lost the unfamiliar-bugfix explorer rule")
	}
}

func TestRiskLineRunsBushiRiskFirst(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"run `bushi risk`", "never lowers it", "when it cannot run"} {
		if !strings.Contains(style, want) {
			t.Errorf("output style lacks %q", want)
		}
	}
}

func TestTaskFrontmatterGrammarIsPinned(t *testing.T) {
	var got []string
	for _, f := range TaskFrontmatter {
		got = append(got, f.Key)
	}
	want := []string{"task", "branch", "base", "base-commit", "test", "created", "budget", "budget-source", "forecast", "delivery", "slices"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("task frontmatter keys = %v, want %v", got, want)
	}
}

func TestOutputStyleTeachesTheTaskDocument(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	wants := []string{".bushi/tasks/<name>.md", "bushi task new <name>", "when that call is denied", "fix what the check reports", "`.gitignore`", "Never push"}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("output style lacks %q", want)
		}
	}
}

func section(t *testing.T, text, heading string) string {
	t.Helper()
	start := strings.Index(text, "\n"+heading+"\n")
	if start < 0 {
		t.Fatalf("no %q section", heading)
	}
	rest := text[start+len(heading)+2:]
	if end := strings.Index(rest, "\n### "); end >= 0 {
		rest = rest[:end]
	}
	if end := strings.Index(rest, "\n## "); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

func TestBuiltInGuidanceSharesCodeRulesWithWriterAndStaysSmall(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	guidance := section(t, style, "### Code and conduct")
	if tokens := len(guidance) / 4; tokens > 500 {
		t.Errorf("built-in guidance is about %d tokens, ceiling 500", tokens)
	}
	writer := agentByName(t, "bushi-writer").Body
	for _, rule := range []string{"Write the minimal code the task needs", "Comment only a non-obvious why", "Never introduce injection-class vulnerabilities"} {
		if !strings.Contains(guidance, rule) || !strings.Contains(writer, rule) {
			t.Errorf("rule %q must be in both the guidance and the writer body", rule)
		}
	}
}

func TestSlicingRulesRenderTheBudgetAndTheFallback(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	slicing := section(t, style, "### Delivery and slicing")
	for _, want := range []string{fmt.Sprint(DefaultThresholds.SliceBudget), "bushi-slice-plan", "bushi-work-unit-commits", "bushi-slice-diff", "git diff --numstat -M", "itemized forecast", "build", "ceiling"} {
		if !strings.Contains(slicing, want) {
			t.Errorf("slicing section lacks %q", want)
		}
	}
}

func TestTaskDocumentKeepsThePlanWhetherOrNotTheSkillLoads(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	taskdoc := section(t, style, "### Task document")
	skill, doc := strings.Index(taskdoc, "call the Skill tool with `bushi-slice-plan`"), strings.Index(taskdoc, "bushi task new <name>")
	if skill < 0 || doc < skill || strings.Contains(taskdoc, "`slices` empty when unknown") {
		t.Error("task document section must call bushi-slice-plan, then create the document")
	}
	slicing := section(t, style, "### Delivery and slicing")
	for _, want := range []string{"Whether or not a skill loaded", "`budget`, `budget-source`, `forecast` and `slices`", "budget: exception"} {
		if !strings.Contains(slicing, want) {
			t.Errorf("slicing section lacks %q", want)
		}
	}
}

func TestOverBudgetPlanStopsEvenWhenTheWholeChangeWasAsked(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	taskdoc := section(t, style, "### Task document")
	if !strings.Contains(taskdoc, "end the turn there and wait; the build is not authorized until the user answers") {
		t.Error("the task document section lost the over-budget stop")
	}
	if !strings.Contains(style, "A request for the whole change at once never authorizes building a large task over the slice budget") {
		t.Error("routing must say a request for the whole change does not lift the over-budget stop")
	}
}

func TestMultiUnitTaskOverBudgetIsLarge(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("two or more units whose estimated total exceeds the slice budget of %d changed lines", DefaultThresholds.SliceBudget)
	if !strings.Contains(style, want) {
		t.Errorf("output style lacks %q", want)
	}
}

func TestSlicesUseTheOneLineForm(t *testing.T) {
	for _, f := range TaskFrontmatter {
		if f.Key == "slices" && (!strings.Contains(f.Value, "- <number> <name> <tasks, comma-separated> <start sha>") || !strings.Contains(f.Value, "without the start sha until the slice starts")) {
			t.Errorf("slices value = %q", f.Value)
		}
	}
}

func TestRemoteRuleStaysInThePromptWithoutTheSuppressedPromptClaim(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(style, "Permission to develop locally does not authorize remote work") {
		t.Error("output style lost the remote-operation rule")
	}
	if strings.Contains(strings.ToLower(style), "suppress") {
		t.Error("output style claims that some mode suppresses prompts; Bushi's ask rules prompt in every mode")
	}
}

const (
	styleDocsLine  = "Before coding against a library API not already used in this repo, look up its docs with context7; queries name public libraries only."
	writerDocsLine = "Before writing code against a library API you have not already seen used in this repo, or when a library error or version change is the problem, look up its docs with context7 (resolve the id once, then one specific query); skip it when the repo already shows the usage. Queries name public libraries only: no proprietary code, internal identifiers, or secrets."
)

func TestDocsLookupGuidanceFollowsTheOptOut(t *testing.T) {
	tests := []struct {
		name string
		f    Features
		want bool
	}{
		{"installed by default", Features{}, true},
		{"omitted when opted out", Features{NoDocsLookup: true}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			style, err := OutputStyle(DefaultThresholds, tt.f)
			if err != nil {
				t.Fatal(err)
			}
			agents, err := Agents(DefaultThresholds, tt.f)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(section(t, style, "### Code and conduct"), styleDocsLine); got != tt.want {
				t.Errorf("style has the short line = %v, want %v", got, tt.want)
			}
			if strings.Contains(style, "resolve the id once") {
				t.Error("the full line belongs only to the writer body")
			}
			for _, a := range agents {
				has := strings.Contains(a.Body, writerDocsLine)
				if want := tt.want && a.Name == "bushi-writer"; has != want {
					t.Errorf("%s has the full line = %v, want %v", a.Name, has, want)
				}
				if a.Access == AccessRead && strings.Contains(a.Body, "context7") {
					t.Errorf("%s has no MCP tools, yet mentions context7", a.Name)
				}
			}
		})
	}
}

func TestEveryBulletStartsItsOwnLine(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	agents, err := Agents(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{"output style": style}
	for _, a := range agents {
		texts[a.Name] = a.Body
	}
	for name, text := range texts {
		for _, line := range strings.Split(text, "\n") {
			if strings.Contains(line, ".- ") {
				t.Errorf("%s: a bullet is joined to the previous one: %q", name, line)
			}
		}
	}
}
