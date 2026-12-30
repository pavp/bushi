package content

import (
	"slices"
	"strings"
	"testing"
)

var testCatalog = []Model{
	{ID: "opus", Efforts: EffortLevels},
	{ID: "claude-opus-4-6", Efforts: []string{"low", "medium", "high", "max"}},
	{ID: "claude-haiku-4-5"},
	{ID: "acme/x", Efforts: []string{"minimal", "high"}, EffortOptional: true},
}

func TestCheckOverride(t *testing.T) {
	cases := []struct {
		name, model, effort string
		wantErr, wantWarn   string
	}{
		{name: "pinned model with a supported effort", model: "opus", effort: "high"},
		{name: "effort alone keeps the session model", effort: "max"},
		{name: "pinned model that supports effort needs one", model: "opus", wantErr: "needs an effort"},
		{name: "context window suffix matches the catalog", model: "claude-opus-4-6[1m]", effort: "high"},
		{name: "unsupported level falls back with a warning", model: "claude-opus-4-6", effort: "xhigh", wantWarn: "runs as high"},
		{name: "model without effort support ignores effort", model: "claude-haiku-4-5", effort: "low", wantWarn: "does not support effort"},
		{name: "model without effort support needs none", model: "claude-haiku-4-5"},
		{name: "optional effort may be left out", model: "acme/x"},
		{name: "a runtime's own effort level", model: "acme/x", effort: "minimal"},
		{name: "a level an optional effort lacks", model: "acme/x", effort: "turbo", wantWarn: `no "turbo" effort; it has minimal, high`},
		{name: "unknown ID accepts any effort with a warning", model: "gateway-model", effort: "xhigh", wantWarn: "not in the catalog"},
		{name: "unknown ID needs no effort", model: "gateway-model", wantWarn: "not in the catalog"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			warns, err := CheckOverride(testCatalog, tc.model, tc.effort)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			got := strings.Join(warns, "\n")
			if tc.wantWarn == "" && got != "" {
				t.Errorf("unexpected warnings: %q", got)
			}
			if !strings.Contains(got, tc.wantWarn) {
				t.Errorf("warnings = %q, want %q", got, tc.wantWarn)
			}
		})
	}
}

// The lens agent takes the reviewer's model and effort, so the user sets one agent for a whole review.
func TestTheReviewersModelIsTheWholeReviews(t *testing.T) {
	for name, want := range map[string]string{"bushi-review-lens": "bushi-reviewer", "bushi-reviewer": "bushi-reviewer", "bushi-writer": "bushi-writer"} {
		if got := OverrideName(name); got != want {
			t.Errorf("OverrideName(%q) = %q, want %q", name, got, want)
		}
	}
	if slices.Contains(AgentNames(), "bushi-review-lens") {
		t.Error("the lens agent has a model of its own to set")
	}
}

func TestAgentNamesFollowInstallOrder(t *testing.T) {
	want := []string{"bushi-writer", "bushi-explorer", "bushi-verifier", "bushi-reviewer"}
	if got := AgentNames(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("AgentNames = %v, want %v", got, want)
	}
}
