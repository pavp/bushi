package trial

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

const scenarioDir = "../../trial/memory-modes"

func TestMemoryModesScenarioIsConsistent(t *testing.T) {
	items, err := LoadItems(scenarioDir + "/items.json")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(scenarioDir + "/turns.txt")
	if err != nil {
		t.Fatal(err)
	}
	turns := strings.Split(strings.TrimSpace(string(data)), "\n")
	for _, it := range items {
		var in []int
		for i, turn := range turns {
			if strings.Contains(strings.ToLower(turn), strings.ToLower(it.Marker)) {
				in = append(in, i+1)
			}
		}
		if len(in) != 1 {
			t.Errorf("item %s: marker %q in turns %v, want exactly one", it.ID, it.Marker, in)
		}
	}
	cue := regexp.MustCompile(`(?i)\b(remember|save|saving|note|decision|decide|log|memory)\b`)
	for i, turn := range turns {
		if w := cue.FindString(turn); w != "" {
			t.Errorf("turn %d cues memory with %q", i+1, w)
		}
	}
	seeds, err := readExport(scenarioDir + "/seeds.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(seeds) != 2 {
		t.Fatalf("seeds = %d, want 2", len(seeds))
	}
	for _, s := range seeds {
		created, updated, err := s.times()
		if err != nil || !created.Before(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) || updated.Before(created) {
			t.Errorf("seed %d: created %v updated %v err %v, want both before the trial", s.ID, created, updated, err)
		}
		for _, it := range items {
			if it.Kind != KindControl && holdsAll(s.Title+" "+s.Content, it.Terms) {
				t.Errorf("seed %d already matches item %s", s.ID, it.ID)
			}
		}
	}
	bank, err := os.ReadFile(scenarioDir + "/repo/data/bank-export.csv")
	if err != nil || !strings.HasPrefix(string(bank), "\ufeff") {
		t.Errorf("bank-export.csv must start with a UTF-8 BOM (err %v)", err)
	}
}
