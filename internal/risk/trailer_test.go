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
	}
	for _, tt := range tests {
		items, found := Trailer(tt.msg)
		if found != tt.found || !slices.Equal(items, tt.items) {
			t.Errorf("Trailer(%q) = %v, %v; want %v, %v", tt.msg, items, found, tt.items, tt.found)
		}
	}
}
