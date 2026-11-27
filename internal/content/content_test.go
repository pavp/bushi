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

const maxStyleTokens = 7000

func TestOutputStyleHasNoUnresolvedTemplate(t *testing.T) {
	got, err := OutputStyle()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "{{") || strings.Contains(got, "}}") {
		t.Errorf("rendered style keeps template syntax:\n%s", got)
	}
}

func TestOutputStyleHasPersonaSection(t *testing.T) {
	got, err := OutputStyle()
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(got, "\n## Persona\n"); n != 1 {
		t.Errorf("want one ## Persona section, got %d", n)
	}
}

func TestOutputStyleStatesEachRuleOnce(t *testing.T) {
	got, err := OutputStyle()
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

func TestOutputStyleSize(t *testing.T) {
	got, err := OutputStyle()
	if err != nil {
		t.Fatal(err)
	}
	if tokens := len(got) / 4; tokens > maxStyleTokens {
		t.Errorf("style is about %d tokens, ceiling %d", tokens, maxStyleTokens)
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
	err := fs.WalkDir(templates, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(templates, path)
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
	if _, err := renderFS(fsys, "x.md.tmpl"); err == nil {
		t.Error("want an error for an unknown threshold")
	}
}

func TestOutputStyleRoutesToBushiAgentsWithLaunchSections(t *testing.T) {
	got, err := OutputStyle()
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
	got, err := OutputStyle()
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
	got, err := OutputStyle()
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
