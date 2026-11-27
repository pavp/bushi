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
