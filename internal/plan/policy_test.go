package plan

import (
	"bytes"
	"testing"

	"github.com/pavp/bushi/internal/manifest"
)

func classifyOneDesired(d Desired, m *manifest.Manifest, disk Observed) Decision {
	return Classify([]Desired{d}, m, func(manifest.Entry) Observed { return disk })[0]
}

func TestOverwriteIfDecidesAtPlanTimeAndRecordsOutcome(t *testing.T) {
	isDefault := func(foreign []byte) bool { return bytes.Equal(foreign, []byte(`"default"`)) }
	d := Desired{Entry: manifest.Entry{ID: "env.X", Kind: manifest.KindJSON, Hash: "want"}, OnForeign: OverwriteIf, Overwritable: isDefault}
	empty := manifest.New("claude-code")

	got := classifyOneDesired(d, empty, Observed{Present: true, Hash: "theirs", Raw: []byte(`"default"`)})
	if got.State != Overwrite || got.Outcome != OutcomeOverwritten || got.Previous == nil || string(got.Previous.Value) != `"default"` {
		t.Errorf("predicate true: %+v", got)
	}
	got = classifyOneDesired(d, empty, Observed{Present: true, Hash: "theirs", Raw: []byte(`"custom"`)})
	if got.State != Foreign {
		t.Errorf("predicate false: state = %s, want foreign", got.State)
	}
	got = classifyOneDesired(d, empty, Observed{Present: true, Hash: "want", Raw: []byte(`"default"`)})
	if got.State != Foreign {
		t.Errorf("identical foreign value: state = %s, want foreign (never claimed)", got.State)
	}
}

func TestSeedOnce(t *testing.T) {
	denyAbsent := func(doc []byte) bool { return !bytes.Contains(doc, []byte(`"deny"`)) }
	d := Desired{Entry: manifest.Entry{ID: "deny.ssh", Kind: manifest.KindJSONElement, Hash: "want"}, SeedIf: denyAbsent}
	empty := manifest.New("claude-code")
	seeded := manifest.New("claude-code")
	seeded.Artifacts = []manifest.Entry{{ID: "deny.ssh", Hash: "want", Seeded: true}}

	tests := []struct {
		name string
		m    *manifest.Manifest
		disk Observed
		want State
	}{
		{"precondition holds: seeded", empty, Observed{Doc: []byte(`{}`)}, Create},
		{"precondition fails: not seeded", empty, Observed{Doc: []byte(`{"permissions": {"deny": []}}`)}, SeedSkipped},
		{"user removed the seed: never re-added", seeded, Observed{Doc: []byte(`{"permissions": {"deny": []}}`)}, SeedRemoved},
		{"seed still present: unchanged", seeded, Observed{Present: true, Hash: "want"}, Unchanged},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := classifyOneDesired(d, tt.m, tt.disk); got.State != tt.want {
				t.Errorf("state = %s, want %s", got.State, tt.want)
			}
		})
	}
}
