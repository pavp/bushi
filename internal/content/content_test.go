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
	got, err := OutputStyle(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "{{") || strings.Contains(got, "}}") {
		t.Errorf("rendered style keeps template syntax:\n%s", got)
	}
}

func TestOutputStyleHasPersonaSection(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(got, "\n## Persona\n"); n != 1 {
		t.Errorf("want one ## Persona section, got %d", n)
	}
}

func TestOutputStyleStatesEachRuleOnce(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds)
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
	got, err := OutputStyle(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	agents, err := Agents(DefaultThresholds)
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
	if _, err := renderFS(fsys, "x.md.tmpl", DefaultThresholds); err == nil {
		t.Error("want an error for an unknown threshold")
	}
}

func TestOutputStyleRoutesToBushiAgentsWithLaunchSections(t *testing.T) {
	got, err := OutputStyle(DefaultThresholds)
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
	got, err := OutputStyle(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []string{"1. data or irreversible effects", "2. security", "3. contracts others consume", "4. concurrency", "5. delivery or environment", "6. no test would catch"} {
		if !strings.Contains(got, item) {
			t.Errorf("risk list lacks %q", item)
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
	got, err := OutputStyle(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	wants := []string{".bushi/tasks/<name>.md", "git rev-parse --git-path info/exclude", "## Specs", "## Scope", "## Tasks", "## Notes", "## Log", "Never push"}
	for _, f := range TaskFrontmatter {
		wants = append(wants, f.Key+": ")
	}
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
	style, err := OutputStyle(DefaultThresholds)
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
	style, err := OutputStyle(DefaultThresholds)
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
	style, err := OutputStyle(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	taskdoc := section(t, style, "### Task document")
	skill, doc, exclude := strings.Index(taskdoc, "call the Skill tool with `bushi-slice-plan`"), strings.Index(taskdoc, "write `.bushi/tasks/<name>.md`"), strings.Index(taskdoc, "git check-ignore -q .bushi/")
	if skill < 0 || doc < skill || exclude < doc || !strings.Contains(taskdoc, "never stopping for it") || strings.Contains(taskdoc, "`slices` empty when unknown") {
		t.Error("task document section must call bushi-slice-plan, then write the document, then keep it out of git without ever stopping for that step")
	}
	slicing := section(t, style, "### Delivery and slicing")
	for _, want := range []string{"Whether or not a skill loaded", "`budget`, `budget-source`, `forecast` and `slices`", "budget: exception"} {
		if !strings.Contains(slicing, want) {
			t.Errorf("slicing section lacks %q", want)
		}
	}
}

func TestOverBudgetPlanStopsEvenWhenTheWholeChangeWasAsked(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	taskdoc := section(t, style, "### Task document")
	stop, exclude := strings.Index(taskdoc, "end the turn there and wait"), strings.Index(taskdoc, "git check-ignore -q .bushi/")
	if stop < 0 || exclude < stop || !strings.Contains(taskdoc[:exclude], "\n- ") {
		t.Error("the over-budget stop must come before, and in another bullet than, the exclude step")
	}
	if !strings.Contains(style, "A request for the whole change at once never authorizes building a large task over the slice budget") {
		t.Error("routing must say a request for the whole change does not lift the over-budget stop")
	}
}

func TestMultiUnitTaskOverBudgetIsLarge(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds)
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
		if f.Key == "slices" && !strings.Contains(f.Value, "- <number> <name> <tasks, comma-separated> <start sha>") {
			t.Errorf("slices value = %q", f.Value)
		}
	}
}

func TestRemoteRuleStaysInThePromptWithoutTheSuppressedPromptClaim(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds)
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
