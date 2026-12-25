package claude

import (
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
)

func TestModelCatalogChecksOverrides(t *testing.T) {
	cat := Adapter{}.Models()
	cases := []struct {
		name, model, effort string
		wantErr, wantWarn   string
	}{
		{name: "every alias takes every level", model: "fable", effort: "xhigh"},
		{name: "alias needs an effort", model: "sonnet", wantErr: "needs an effort"},
		{name: "full ID with a 1M suffix", model: "claude-opus-5-5[1m]", effort: "max"},
		{name: "Opus 5.6 takes every level", model: "claude-opus-5-6", effort: "xhigh"},
		{name: "Sonnet 5.6 takes every level", model: "claude-sonnet-5-6", effort: "max"},
		{name: "Opus 4.6 lacks xhigh", model: "claude-opus-4-6", effort: "xhigh", wantWarn: "runs as high"},
		{name: "Haiku 4.5 has no effort", model: "claude-haiku-4-5", effort: "low", wantWarn: "does not support effort"},
		{name: "dated ID is not in the catalog", model: "claude-sonnet-4-5-20250929", effort: "high", wantWarn: "not in the catalog"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			warns, err := content.CheckOverride(cat, tc.model, tc.effort)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(warns, "\n"); !strings.Contains(got, tc.wantWarn) || (tc.wantWarn == "" && got != "") {
				t.Errorf("warnings = %q, want %q", got, tc.wantWarn)
			}
		})
	}
}

func TestCatalogMarksTheAliases(t *testing.T) {
	var aliases []string
	for _, m := range (Adapter{}).Models() {
		if m.Alias {
			aliases = append(aliases, m.ID)
		}
	}
	if got := strings.Join(aliases, " "); got != "sonnet opus haiku fable" {
		t.Errorf("aliases = %q, want sonnet opus haiku fable", got)
	}
}
