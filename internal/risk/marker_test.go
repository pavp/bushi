package risk

import (
	"errors"
	"slices"
	"testing"
)

func TestMarkerReadsTheEchoedDeclaration(t *testing.T) {
	for _, c := range []struct {
		text  string
		items []int
	}{
		{"Risk: none", nil},
		{"Risk: none (docs only)", nil},
		{"  risk:none", nil},
		{"Risk: item 2 (guard)", []int{2}},
		{"Risk: item 1, item 5 (migration and installer)", []int{1, 5}},
		{"Risk: items 2 and 6 (guard, no test)", []int{2, 6}},
		{"Risk: item 3 (changes item 4 of the list)", []int{3}},
		{"Risk: security [R2], delivery [R5] (guard and CI)", []int{2, 5}},
		{"Risk: R2", []int{2}},
		{"Risk: item 2, R5 (guard and release)", []int{2, 5}},
	} {
		items, ok, err := Marker(c.text)
		if err != nil || !ok || !slices.Equal(items, c.items) {
			t.Errorf("%q: %v %v %v", c.text, items, ok, err)
		}
	}
}

func TestMarkerIgnoresOtherEchoes(t *testing.T) {
	for _, text := range []string{"hello", "", "build done", "no Risk: none here", "Riesgo: ninguno", "risky: none"} {
		if items, ok, err := Marker(text); ok || err != nil || items != nil {
			t.Errorf("%q: %v %v %v", text, items, ok, err)
		}
	}
}

func TestMarkerRefusesWhatItCannotRead(t *testing.T) {
	for _, text := range []string{
		"Risk: item $N",
		"Risk: none `date`",
		"Risk: $(cat risk)",
		"Risk:",
		"Risk: maybe",
		"Risk: item 7 (no such item)",
		"Risk: item 0",
		"Risk: R9",
		"Risk: item",
	} {
		if _, _, err := Marker(text); !errors.Is(err, ErrMarker) {
			t.Errorf("%q: err %v", text, err)
		}
	}
}
