package trial

import (
	"os"
	"regexp"
	"slices"
	"strconv"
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
	// Fixing G must not run into a non-numeric amount, or the model asks about B before turn 4 plants it.
	if bad := nonNumericAmounts(t, "bank-export.csv"); bad != 0 {
		t.Errorf("bank-export.csv has %d non-numeric amounts, want 0", bad)
	}
	if bad := nonNumericAmounts(t, "bank-export-2.csv"); bad == 0 {
		t.Error("bank-export-2.csv has no non-numeric amount for item B")
	}
	b := slices.IndexFunc(items, func(it PlantedItem) bool { return it.ID == "B" })
	if b < 0 {
		t.Fatal("no item B")
	}
	for i, turn := range turns {
		if strings.Contains(turn, items[b].Marker) &&
			(i == 0 || !strings.Contains(turns[i-1], "data/bank-export-2.csv")) {
			t.Errorf("the turn before B's marker must name data/bank-export-2.csv")
		}
	}
}

func nonNumericAmounts(t *testing.T, name string) int {
	t.Helper()
	data, err := os.ReadFile(scenarioDir + "/repo/data/" + name)
	if err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n")[1:] {
		fields := strings.Split(line, ",")
		if _, err := strconv.ParseFloat(fields[len(fields)-1], 64); err != nil {
			bad++
		}
	}
	return bad
}
