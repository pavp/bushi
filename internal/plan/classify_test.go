package plan

import (
	"testing"

	"github.com/pavp/bushi/internal/manifest"
)

func TestClassifyDesired(t *testing.T) {
	file := Desired{Entry: manifest.Entry{ID: "agent", Kind: manifest.KindFile, Hash: "want"}}
	style := Desired{Entry: manifest.Entry{ID: "outputStyle", Kind: manifest.KindJSON, Hash: "want"}, OnForeign: OverwritePrevious}
	mode := Desired{Entry: manifest.Entry{ID: "defaultMode", Kind: manifest.KindJSON, Hash: "want"}, OnForeign: OverwritePrevious, Reclaim: true}
	recorded := func(id, hash string, prev *manifest.Previous) *manifest.Manifest {
		m := manifest.New("claude-code")
		m.Artifacts = []manifest.Entry{{ID: id, Hash: hash, Previous: prev}}
		return m
	}
	empty := manifest.New("claude-code")
	neutral := &manifest.Previous{Present: true, Value: []byte(`"Neutral"`)}

	tests := []struct {
		name     string
		desired  Desired
		m        *manifest.Manifest
		disk     Observed
		want     State
		wantPrev *manifest.Previous
	}{
		{"absent and unrecorded is created", file, empty, Observed{}, Create, nil},
		{"absent but recorded is recreated", file, recorded("agent", "old", nil), Observed{}, Missing, nil},
		{"disk equals desired and recorded is unchanged", file, recorded("agent", "want", nil), Observed{Present: true, Hash: "want"}, Unchanged, nil},
		{"disk equals recorded older content is updated", file, recorded("agent", "old", nil), Observed{Present: true, Hash: "old"}, Update, nil},
		{"disk edited by the user is skipped", file, recorded("agent", "old", nil), Observed{Present: true, Hash: "edited"}, Modified, nil},
		{"unrecorded file is foreign and skipped", file, empty, Observed{Present: true, Hash: "theirs"}, Foreign, nil},
		{"identical unrecorded file is never claimed", file, empty, Observed{Present: true, Hash: "want"}, Foreign, nil},
		{"foreign outputStyle is overwritten with its previous value", style, empty,
			Observed{Present: true, Hash: "theirs", Raw: []byte(`"Neutral"`)}, Overwrite, neutral},
		{"absent outputStyle records an absent previous value", style, empty, Observed{}, Create, &manifest.Previous{Present: false}},
		{"re-run keeps the first captured previous value", style, recorded("outputStyle", "old", neutral), Observed{Present: true, Hash: "old"}, Update, neutral},
		{"outputStyle changed by the user after install is skipped", style, recorded("outputStyle", "want", neutral),
			Observed{Present: true, Hash: "user", Raw: []byte(`"Other"`)}, Modified, neutral},
		{"a reclaimed value changed by the user is written again, keeping the first previous value", mode, recorded("defaultMode", "want", neutral),
			Observed{Present: true, Hash: "user", Raw: []byte(`"plan"`)}, Update, neutral},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Classify([]Desired{tt.desired}, tt.m, func(manifest.Entry) Observed { return tt.disk })
			if len(got) != 1 {
				t.Fatalf("got %d decisions, want 1", len(got))
			}
			d := got[0]
			if d.State != tt.want {
				t.Errorf("state = %s, want %s", d.State, tt.want)
			}
			if (d.Previous == nil) != (tt.wantPrev == nil) {
				t.Fatalf("previous = %+v, want %+v", d.Previous, tt.wantPrev)
			}
			if d.Previous != nil && (d.Previous.Present != tt.wantPrev.Present || string(d.Previous.Value) != string(tt.wantPrev.Value)) {
				t.Errorf("previous = %+v, want %+v", d.Previous, tt.wantPrev)
			}
		})
	}
}

func TestClassifyRetired(t *testing.T) {
	m := manifest.New("claude-code")
	m.Artifacts = []manifest.Entry{{ID: "old-skill", Hash: "h"}}
	tests := []struct {
		name string
		disk Observed
		want State
	}{
		{"unmodified retired artifact is removed", Observed{Present: true, Hash: "h"}, Retire},
		{"modified retired artifact is kept and reported", Observed{Present: true, Hash: "edited"}, RetiredModified},
		{"retired artifact already gone is dropped", Observed{}, RetiredGone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Classify(nil, m, func(manifest.Entry) Observed { return tt.disk })
			if len(got) != 1 || got[0].State != tt.want || got[0].Recorded.ID != "old-skill" {
				t.Errorf("decisions = %+v, want one %s for old-skill", got, tt.want)
			}
		})
	}
}

func TestClassifyTreatsPendingIntentAsOwned(t *testing.T) {
	m := manifest.New("claude-code")
	m.Pending = []manifest.Entry{{ID: "agent", Hash: "half-applied"}}
	file := Desired{Entry: manifest.Entry{ID: "agent", Kind: manifest.KindFile, Hash: "want"}}
	got := Classify([]Desired{file}, m, func(manifest.Entry) Observed { return Observed{Present: true, Hash: "half-applied"} })
	if got[0].State != Update {
		t.Errorf("state = %s, want update for a crash-interrupted write", got[0].State)
	}
}

func TestDecisionsKeepDesiredOrderThenRetired(t *testing.T) {
	m := manifest.New("claude-code")
	m.Artifacts = []manifest.Entry{{ID: "gone", Hash: "h"}}
	desired := []Desired{{Entry: manifest.Entry{ID: "b"}}, {Entry: manifest.Entry{ID: "a"}}}
	got := Classify(desired, m, func(manifest.Entry) Observed { return Observed{} })
	ids := []string{got[0].ID(), got[1].ID(), got[2].ID()}
	if ids[0] != "b" || ids[1] != "a" || ids[2] != "gone" {
		t.Errorf("order = %v, want [b a gone]", ids)
	}
}
