package content

import (
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

const maxStyleTokens = 3000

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
		if line == "" || strings.HasPrefix(line, "#") {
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
			literal := regexp.MustCompile(fmt.Sprintf(`(^|[^0-9A-Za-z])%d([^0-9]|$)`, v))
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
