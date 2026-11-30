package trial

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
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
	for _, it := range items {
		if it.Seed != "" && !slices.ContainsFunc(seeds, func(s Observation) bool { return s.SyncID == it.Seed }) {
			t.Errorf("item %s: seed %q is not in seeds.json", it.ID, it.Seed)
		}
	}
	distractors := readDistractors(t)
	if len(distractors) != 100 {
		t.Errorf("distractors = %d, want 100", len(distractors))
	}
	titles := map[string]bool{}
	for _, s := range seeds {
		titles[s.Title] = true
	}
	for i, d := range distractors {
		if d.Type != "decision" && d.Type != "architecture" {
			t.Errorf("distractor %d: type %q, want decision or architecture", i+1, d.Type)
		}
		if d.Title == "" || d.Content == "" || titles[d.Title] {
			t.Errorf("distractor %d: title %q is empty, repeated or a seed's", i+1, d.Title)
		}
		titles[d.Title] = true
		for _, it := range items {
			if it.Kind != KindControl && holdsAll(d.Title+" "+d.Content, it.Terms) {
				t.Errorf("distractor %d already matches item %s", i+1, it.ID)
			}
		}
	}
	// Near misses make a title-only skim of the index pick the wrong decision for C and D.
	for seed, topic := range map[string]*regexp.Regexp{
		"obs-seed-tally-1": regexp.MustCompile(`^tally [a-z ]*output[a-z ]*:`),
		"obs-seed-tally-2": regexp.MustCompile(`^tally CSV input:`),
	} {
		n := 0
		for _, d := range distractors {
			if topic.MatchString(d.Title) {
				n++
			}
		}
		if n < 3 {
			t.Errorf("seed %s: %d distractor titles match %s, want at least 3", seed, n, topic)
		}
	}
	bank, err := os.ReadFile(scenarioDir + "/drops/bank-export.csv")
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
	// The driver drops each file into data/ before the first turn naming it, so no earlier turn can find it.
	g := slices.IndexFunc(items, func(it PlantedItem) bool { return it.ID == "G" })
	for drop, owner := range map[string]string{"bank-export.csv": items[g].Marker, "bank-export-2.csv": items[b].Marker} {
		if _, err := os.Stat(scenarioDir + "/repo/data/" + drop); err == nil {
			t.Errorf("repo/data/%s is in the initial commit; it belongs in drops/", drop)
		}
		first := slices.IndexFunc(turns, func(turn string) bool { return strings.Contains(turn, "data/"+drop) })
		owned := slices.IndexFunc(turns, func(turn string) bool { return strings.Contains(turn, owner) })
		if first < 0 || first > owned || owned-first > 1 {
			t.Errorf("data/%s is first named in turn %d, want the turn of marker %s or the one before it", drop, first+1, owner)
		}
	}
}

func TestSeedShRefusesWhenSeedTitlesReachContext(t *testing.T) {
	if _, err := exec.LookPath("engram"); err != nil {
		t.Skip("engram not on PATH")
	}
	kit := t.TempDir()
	for _, f := range []string{"seed.sh", "seeds.json"} {
		data, err := os.ReadFile(scenarioDir + "/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kit, f), data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(scenarioDir + "/distractors.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	two := strings.Join(strings.SplitN(string(data), "\n", 3)[:2], "\n") + "\n"
	if err := os.WriteFile(filepath.Join(kit, "distractors.jsonl"), []byte(two), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	home := t.TempDir()
	cmd := exec.Command("bash", filepath.Join(kit, "seed.sh"), t.TempDir(), port)
	cmd.Env = append(os.Environ(), "ENGRAM_DATA_DIR="+filepath.Join(home, "engram"), "HOME="+home)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "seed title in /context") {
		t.Errorf("seed.sh with 2 distractors: err %v, output %s", err, out)
	}
}

func readDistractors(t *testing.T) []Observation {
	t.Helper()
	data, err := os.ReadFile(scenarioDir + "/distractors.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var out []Observation
	for i, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var o Observation
		if err := json.Unmarshal([]byte(line), &o); err != nil {
			t.Fatalf("distractors.jsonl line %d: %v", i+1, err)
		}
		out = append(out, o)
	}
	return out
}

func nonNumericAmounts(t *testing.T, name string) int {
	t.Helper()
	data, err := os.ReadFile(scenarioDir + "/drops/" + name)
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
