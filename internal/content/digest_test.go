package content

import "testing"

func TestDigestIsStableAndKeyedByRenderVersion(t *testing.T) {
	a, err := Digest(1)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Digest(1)
	c, _ := Digest(2)
	if a != b {
		t.Error("digest is not deterministic")
	}
	if a == c {
		t.Error("digest ignores the adapter render version")
	}
}

func TestDigestCoversSkillFiles(t *testing.T) {
	state, err := Desired(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := digestOf(state, 1)
	last := &state.Skills[0].Files[len(state.Skills[0].Files)-1]
	last.Content += "changed"
	after, _ := digestOf(state, 1)
	if before == after {
		t.Error("digest ignores skill file content")
	}
}

// The claude-code digest is pinned so a change meant to leave the Claude install alone cannot move it
// unnoticed; update the literal only for a change that is meant to reach installed content.
func TestDigestOfDefaultClaudeStateIsPinned(t *testing.T) {
	const pinned = "39ae5d4b2bf032c9c3f3aa17009b3e62c8187edde466450058c50d52ff2ffc2d"
	got, err := Digest(1)
	if err != nil {
		t.Fatal(err)
	}
	if got != pinned {
		t.Errorf("Digest(1) = %s, want the pinned %s", got, pinned)
	}
}
