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
