package risk

import (
	"slices"
	"testing"
)

func TestTrailer(t *testing.T) {
	tests := []struct {
		msg   string
		items []int
		found bool
	}{
		{"feat: add tokens\n\nRisk: item 2 (auth), item 5 (go.mod)", []int{2, 5}, true},
		{"fix: x\n\nBody.\n\nrisk: none", nil, true},
		{"fix: x\n\nRisk: item 1\nRisk: none", nil, true},
		{"feat: x\n\nThe risk: item 2 here is prose.", nil, false},
		{"feat: lower the risk: item 4 in a subject", nil, false},
		{"feat: x", nil, false},
		{"feat: x\n\nRisk: items 1 and 5 (migration 2024_01, CI)", []int{1, 5}, true},
		{"feat: x\n\nRisk: item 1, 2 (x)", []int{1, 2}, true},
		{"feat: x\n\nRisk: item 2 (calls parse() on item 4)", []int{2}, true},
		{"feat: x\n\nRisk: security [R2] (auth)", nil, false},
		{"feat: x\n\nRisk: low", nil, false},
		{"feat: x\n\nRiesgo: ninguno", nil, false},
		{"feat: x\n\nRisk:", nil, false},
		{"feat: x\n\nRisk: items", nil, false},
		{"feat: x\n\nRisk: R2", nil, false},
		{"feat: x\n\nRisk: none (item 5 not applicable)", nil, true},
		{"feat: x\n\nRisk: none; item 2 touched", nil, true},
		{"feat: x\n\nRisk: item 2 (a (b) 4)", []int{2}, true},
		{"feat: x\n\nRisk: item 5\r\n", []int{5}, true},
	}
	for _, tt := range tests {
		items, found := Trailer(tt.msg)
		if found != tt.found || !slices.Equal(items, tt.items) {
			t.Errorf("Trailer(%q) = %v, %v; want %v, %v", tt.msg, items, found, tt.items, tt.found)
		}
	}
}
