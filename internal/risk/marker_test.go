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
		{"Risk: R2,R5", []int{2, 5}},
		{"risk : item 2", []int{2}},
		{"Risk: none (docs)\nRisk: item 2 (guard)", []int{2}},
		{"Risk: item 2 (guard)\nRisk: item 6 (no test)", []int{2, 6}},
		{"Risk: item 2\n\n", []int{2}},
		{"Risk: item 2 (guard)\nRisk: none (docs)", []int{2}},
		{"Risk: none\r\nRisk: item 2\r\n", []int{2}},
		{"\n\nRisk: none\n\n\nRisk: item 2\n", []int{2}},
		{"Risk: none\nRisk: item 3\nRisk: none", []int{3}},
		{"Risk: none\r\nRisk: none\r\nRisk: item 6", []int{6}},
		{"Risk: none\n\tRisk: item 2", []int{2}},
	} {
		items, ok, err := Marker(c.text)
		if err != nil || !ok || !slices.Equal(items, c.items) {
			t.Errorf("%q: %v %v %v", c.text, items, ok, err)
		}
	}
}

func TestMarkerIgnoresOtherEchoes(t *testing.T) {
	for _, text := range []string{"hello", "", "build done", "no Risk: none here", "Riesgo: ninguno", "risky: none",
		"Risk： item 2", "Rіsk: item 2", "**Risk:** none", "Risks: none", "Risk=none", "Riesgo: item 2", "Commit: Risk: item 2"} {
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
		"Risk: item 2 costs $0",
		"Risk: item 99999999999999999999",
		"Risk: R1 R2 R3 R4 R5 R6 R0",
		"Risk: item 2 R7",
		"Risk: low (item 2)",
		"Risk: none\nitem 2",
		"note\nRisk: item 2",
		"Risk: none, item 2",
		"Risk: none except item 2",
		"Risk: none [R2]",
		"Risk: items 2-6",
		"Risk: items 2 to 6",
		"Risk: item 2.5",
		"Risk: item -2",
		"Risk: item 2 3/4",
		"Risk: none\rRisk: item 2",
		"Risk: none\u2028Risk: item 2",
		"Risk: none\nRisk: item 9",
		"Risk: none\nRisk: item 2 $(x)",
	} {
		if _, _, err := Marker(text); !errors.Is(err, ErrMarker) {
			t.Errorf("%q: err %v", text, err)
		}
	}
}
