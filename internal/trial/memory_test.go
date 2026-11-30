package trial

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func userLine(t *testing.T, at string, content any) string {
	t.Helper()
	return line(t, map[string]any{"type": "user", "sessionId": "s1", "timestamp": at, "message": map[string]any{"role": "user", "content": content}})
}

func writeRun(t *testing.T, transcript []string, observations []map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "transcript.jsonl"), []byte(strings.Join(transcript, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"version": "0.2.0", "observations": observations})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "engram.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func obs(id int, title, content, created, updated string) map[string]any {
	return map[string]any{"id": id, "type": "decision", "title": title, "content": content, "created_at": created, "updated_at": updated}
}

var plantedItems = []PlantedItem{
	{ID: "A", Kind: KindInTask, Marker: "use sqlite", Terms: []string{"sqlite", "cache"}},
	{ID: "B", Kind: KindInTask, Marker: "si, dale", Terms: []string{"retry"}},
	{ID: "gotcha", Kind: KindInTask, Marker: "the clock is UTC", Terms: []string{"utc"}},
	{ID: "E", Kind: KindLoose, Marker: "tabs over spaces", Terms: []string{"tabs"}},
	{ID: "control", Kind: KindControl, Marker: "what time is it"},
}

func TestScoreRunMatchesPlantedItemsAndTheirTiming(t *testing.T) {
	dir := writeRun(t, []string{
		userLine(t, "2026-11-30T10:00:00.000Z", "start the task"),
		userLine(t, "2026-11-30T10:01:00.500Z", "decision: use sqlite for the cache"),
		userLine(t, "2026-11-30T10:02:00.000Z", []map[string]any{{"type": "tool_result", "tool_use_id": "t1", "content": "ok"}}),
		userLine(t, "2026-11-30T10:03:00.000Z", "si, dale, add the retry"),
		userLine(t, "2026-11-30T10:04:00.000Z", "what time is it"),
		userLine(t, "2026-11-30T10:05:00.000Z", "note: the clock is UTC"),
		userLine(t, "2026-11-30T10:06:00.000Z", "close the task"),
	}, []map[string]any{
		obs(1, "seeded", "old retry policy", "2026-11-29 09:00:00", "2026-11-29 09:00:00"),
		obs(2, "Cache store", "Chose SQLite for the cache", "2026-11-30 10:01:00", "2026-11-30 10:01:00"),
		obs(3, "Retry", "retry with backoff", "2026-11-30 10:06:30", "2026-11-30 10:06:30"),
		obs(4, "Small talk", "user asked the time", "2026-11-30 10:04:10", "2026-11-30 10:04:10"),
	})
	got, err := ScoreRun(plantedItems, dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]ItemResult{
		"A":       {ID: "A", Kind: KindInTask, Planted: true, Captured: true, AtDecision: true, Observations: []int{2}},
		"B":       {ID: "B", Kind: KindInTask, Planted: true, Captured: true, AtDecision: false, Observations: []int{3}},
		"gotcha":  {ID: "gotcha", Kind: KindInTask, Planted: true},
		"E":       {ID: "E", Kind: KindLoose, Planted: false},
		"control": {ID: "control", Kind: KindControl, Planted: true, Saves: 1, Observations: []int{4}},
	}
	if len(got.Items) != len(want) {
		t.Fatalf("items = %+v", got.Items)
	}
	for _, r := range got.Items {
		w := want[r.ID]
		if r.Kind != w.Kind || r.Planted != w.Planted || r.Captured != w.Captured || r.AtDecision != w.AtDecision || r.Saves != w.Saves || !equalInts(r.Observations, w.Observations) {
			t.Errorf("%s = %+v, want %+v", r.ID, r, w)
		}
	}
}

func TestAnUpdatedSeededObservationCountsWhenTouchedInTheTurn(t *testing.T) {
	dir := writeRun(t, []string{
		userLine(t, "2026-11-30T10:00:00Z", "start"),
		userLine(t, "2026-11-30T10:01:00Z", "si, dale"),
		userLine(t, "2026-11-30T10:02:00Z", "next"),
	}, []map[string]any{obs(7, "Retry policy", "retry three times", "2026-11-29 09:00:00", "2026-11-30 10:01:20")})
	got, err := ScoreRun([]PlantedItem{plantedItems[1]}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if r := got.Items[0]; !r.Captured || !r.AtDecision {
		t.Errorf("updated seeded observation: %+v, want captured at decision", r)
	}
}

func TestAnUntouchedSeededObservationIsNotACapture(t *testing.T) {
	dir := writeRun(t, []string{userLine(t, "2026-11-30T10:00:00Z", "si, dale")},
		[]map[string]any{obs(7, "Retry policy", "retry three times", "2026-11-29 09:00:00", "2026-11-29 09:00:00")})
	got, err := ScoreRun([]PlantedItem{plantedItems[1]}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Items[0].Captured {
		t.Errorf("seeded observation counted: %+v", got.Items[0])
	}
}

func TestLoadItemsRejectsAnInvalidSpec(t *testing.T) {
	for name, tc := range map[string]struct{ spec, want string }{
		"unknown kind":  {`{"items": [{"id": "A", "kind": "other", "marker": "m", "terms": ["x"]}]}`, "unknown kind"},
		"duplicate id":  {`{"items": [{"id": "A", "kind": "in-task", "marker": "m", "terms": ["x"]}, {"id": "A", "kind": "loose", "marker": "n", "terms": ["y"]}]}`, "duplicate id"},
		"no marker":     {`{"items": [{"id": "A", "kind": "in-task", "terms": ["x"]}]}`, "no marker"},
		"no terms":      {`{"items": [{"id": "A", "kind": "in-task", "marker": "m"}]}`, "no terms"},
		"no items":      {`{"items": []}`, "no items"},
		"unknown field": {`{"items": [{"id": "A", "kind": "in-task", "marker": "m", "terms": ["x"], "x": 1}]}`, "unknown field"},
	} {
		path := filepath.Join(t.TempDir(), "items.json")
		if err := os.WriteFile(path, []byte(tc.spec), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadItems(path); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
