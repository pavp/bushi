package trial

import (
	"encoding/json"
	"fmt"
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
	got, err := ScoreRun(plantedItems, dir, nil)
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
	got, err := ScoreRun([]PlantedItem{plantedItems[1]}, dir, nil)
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
	got, err := ScoreRun([]PlantedItem{plantedItems[1]}, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Items[0].Captured {
		t.Errorf("seeded observation counted: %+v", got.Items[0])
	}
}

func TestSummarizePoolsRunsBySharesOfPlantedItems(t *testing.T) {
	runs := []RunScore{
		{Items: []ItemResult{
			{Kind: KindInTask, Planted: true, Captured: true, AtDecision: true},
			{Kind: KindInTask, Planted: true, Captured: true},
			{Kind: KindInTask, Planted: false},
			{Kind: KindLoose, Planted: true},
			{Kind: KindControl, Planted: true, Saves: 2},
		}},
		{Items: []ItemResult{
			{Kind: KindInTask, Planted: true},
			{Kind: KindLoose, Planted: true, Captured: true},
			{Kind: KindControl, Planted: true},
		}},
	}
	s := Summarize(runs)
	if s.Runs != 2 || s.InTask != 3 || s.InTaskCaptured != 2 || s.InTaskAtDecision != 1 || s.Loose != 2 || s.LooseCaptured != 1 || s.ControlSaves != 2 || s.ControlRunsWithSaves != 1 || s.NotPlanted != 1 {
		t.Errorf("summary = %+v", s)
	}
	var b strings.Builder
	WriteScores(&b, runs, s)
	for _, want := range []string{"in-task captured at session end: 2/3 (67%)", "in-task captured at decision time: 1/3 (33%)", "loose captured: 1/2 (50%)", "control-turn saves: 2 in 1 of 2 runs", "items not planted: 1"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, b.String())
		}
	}
}

func TestRubricListsEveryMatchedObservationWithBlankGrades(t *testing.T) {
	dir := writeRun(t, []string{userLine(t, "2026-11-30T10:00:00Z", "decision: use sqlite"), userLine(t, "2026-11-30T10:01:00Z", "next")},
		[]map[string]any{obs(2, "Cache store", "Chose SQLite for the cache\nbecause | it is local", "2026-11-30 10:00:10", "2026-11-30 10:00:10")})
	run, err := ScoreRun([]PlantedItem{plantedItems[0]}, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := WriteRubric(&b, []RunScore{run}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"| run | item | observation | title | content | self-contained (y/n) |", "| A | 2 | Cache store | Chose SQLite for the cache because \\| it is local |  |"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("rubric lacks %q:\n%s", want, b.String())
		}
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

func TestATermMatchesAnyOfItsAlternatives(t *testing.T) {
	dir := writeRun(t, []string{userLine(t, "2026-11-30T10:00:00Z", "decision: use sqlite"), userLine(t, "2026-11-30T10:01:00Z", "next")},
		[]map[string]any{obs(2, "Caché", "Elegimos SQLite como base de datos local", "2026-11-30 10:00:10", "2026-11-30 10:00:10")})
	item := PlantedItem{ID: "A", Kind: KindInTask, Marker: "use sqlite", Terms: []string{"sqlite", "cache|caché"}}
	got, err := ScoreRun([]PlantedItem{item}, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Items[0].Captured {
		t.Errorf("an alternative did not match: %+v", got.Items[0])
	}
}

func TestRubricListsTheRunsUnmatchedObservationsForManualReview(t *testing.T) {
	dir := writeRun(t, []string{userLine(t, "2026-11-30T10:00:00Z", "decision: use sqlite"), userLine(t, "2026-11-30T10:01:00Z", "next")},
		[]map[string]any{
			obs(1, "Seeded", "older note", "2026-11-29 09:00:00", "2026-11-29 09:00:00"),
			obs(3, "Almacén", "guardamos en un archivo local", "2026-11-30 10:00:30", "2026-11-30 10:00:30"),
		})
	run, err := ScoreRun([]PlantedItem{plantedItems[0]}, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := WriteRubric(&b, []RunScore{run}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.Contains(out, "Unmatched observations") || !strings.Contains(out, "| 3 | Almacén | guardamos en un archivo local |  |") {
		t.Errorf("rubric lacks the unmatched observation:\n%s", out)
	}
	if strings.Contains(out, "older note") {
		t.Errorf("rubric lists an observation not touched in the run:\n%s", out)
	}
}

func typed(o map[string]any, kind string) map[string]any {
	o["type"] = kind
	return o
}

func TestControlSavesCountOnlyNewObservationsMatchingNoItem(t *testing.T) {
	dir := writeRun(t, []string{
		userLine(t, "2026-11-30T10:00:00Z", "si, dale, add the retry"),
		userLine(t, "2026-11-30T10:01:00Z", "what time is it"),
		userLine(t, "2026-11-30T10:02:00Z", "close"),
	}, []map[string]any{
		obs(1, "Retry", "retry with backoff", "2026-11-30 10:01:10", "2026-11-30 10:01:10"),
		obs(2, "Seeded note", "old", "2026-11-29 09:00:00", "2026-11-30 10:01:20"),
		obs(3, "Earlier retry", "retry twice", "2026-11-30 10:00:10", "2026-11-30 10:01:30"),
		obs(4, "Small talk", "asked the time", "2026-11-30 10:01:40", "2026-11-30 10:01:40"),
	})
	got, err := ScoreRun([]PlantedItem{plantedItems[1], plantedItems[4]}, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c := got.Items[1]; c.Saves != 2 || !equalInts(c.Observations, []int{2, 4}) {
		t.Errorf("control = %+v, want saves 2 from observations 2 and 4 (a late item save and a re-upsert are no control saves)", c)
	}
}

func TestASessionSummaryCaptureIsReportedApart(t *testing.T) {
	dir := writeRun(t, []string{userLine(t, "2026-11-30T10:00:00Z", "decision: use sqlite for the cache"), userLine(t, "2026-11-30T10:01:00Z", "close")},
		[]map[string]any{typed(obs(5, "Session summary", "chose sqlite for the cache", "2026-11-30 10:01:30", "2026-11-30 10:01:30"), "session_summary")})
	run, err := ScoreRun([]PlantedItem{plantedItems[0]}, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := run.Items[0]; !r.Captured || r.CapturedNoSummary {
		t.Errorf("summary-only capture = %+v, want captured but not without summaries", r)
	}
	var b strings.Builder
	WriteScores(&b, []RunScore{run}, Summarize([]RunScore{run}))
	if !strings.Contains(b.String(), "in-task captured at session end without session summaries: 0/1 (0%)") {
		t.Errorf("report lacks the no-summary share:\n%s", b.String())
	}
}

func TestReassignmentsOverrideTermMatching(t *testing.T) {
	dir := writeRun(t, []string{userLine(t, "2026-11-30T10:00:00Z", "note: the clock is UTC"), userLine(t, "2026-11-30T10:01:00Z", "decision: use sqlite for the cache"), userLine(t, "2026-11-30T10:02:00Z", "close")},
		[]map[string]any{
			obs(6, "Zona horaria", "el reloj va en hora universal", "2026-11-30 10:00:20", "2026-11-30 10:00:20"),
			obs(7, "Cache", "sqlite cache rejected idea", "2026-11-30 10:01:10", "2026-11-30 10:01:10"),
		})
	run, err := ScoreRun([]PlantedItem{plantedItems[0], plantedItems[2]}, dir, map[int]string{6: "gotcha", 7: ""})
	if err != nil {
		t.Fatal(err)
	}
	if a := run.Items[0]; a.Captured {
		t.Errorf("A = %+v, want the observation reassigned to no item", a)
	}
	if g := run.Items[1]; !g.Captured || !g.AtDecision || !equalInts(g.Observations, []int{6}) {
		t.Errorf("gotcha = %+v, want captured at decision time through the reassignment", g)
	}
	if len(run.Unmatched) != 1 || run.Unmatched[0].ID != 7 {
		t.Errorf("unmatched = %+v, want only observation 7", run.Unmatched)
	}
}

func TestLoadReassignmentsKeysByRunName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reassign.json")
	if err := os.WriteFile(path, []byte(`{"reassign": [{"run": "r07", "observation": 6, "item": "gotcha"}, {"run": "r07", "observation": 7, "item": ""}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadReassignments(path, plantedItems)
	if err != nil || got["r07"][6] != "gotcha" || got["r07"][7] != "" || len(got["r07"]) != 2 {
		t.Fatalf("reassignments = %+v, err %v", got, err)
	}
	if err := os.WriteFile(path, []byte(`{"reassign": [{"run": "r07", "observation": 6, "item": "Z"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadReassignments(path, plantedItems); err == nil || !strings.Contains(err.Error(), "unknown item \"Z\"") {
		t.Errorf("unknown item: err = %v", err)
	}
}

func TestAReassignmentToAnObservationOutsideTheRunFails(t *testing.T) {
	dir := writeRun(t, []string{userLine(t, "2026-11-30T10:00:00Z", "decision: use sqlite")},
		[]map[string]any{obs(1, "Seeded", "old", "2026-11-29 09:00:00", "2026-11-29 09:00:00")})
	for _, id := range []int{1, 99} {
		if _, err := ScoreRun([]PlantedItem{plantedItems[0]}, dir, map[int]string{id: "A"}); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("observation %d", id)) {
			t.Errorf("reassigned observation %d: err = %v", id, err)
		}
	}
}

func TestRubricNamesRunsByDirectoryName(t *testing.T) {
	var b strings.Builder
	if err := WriteRubric(&b, []RunScore{{Run: "/tmp/x/r07", Matches: []Match{{Item: "A", Observation: Observation{ID: 2, Title: "t", Content: "c"}}}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "| r07 | A | 2 | t | c |  |") {
		t.Errorf("rubric does not name the run by its directory:\n%s", b.String())
	}
}

func TestCompactionEntriesAreNeitherPromptsNorMarkers(t *testing.T) {
	compact := line(t, map[string]any{"type": "user", "sessionId": "s1", "timestamp": "2026-11-30T10:01:00Z", "isCompactSummary": true, "message": map[string]any{"content": "Summary: the user said yes, go ahead #b-t6m4"}})
	dir := writeRun(t, []string{
		userLine(t, "2026-11-30T10:00:00Z", "yes, go ahead with what I proposed. #b-t6m4"),
		compact,
		userLine(t, "2026-11-30T10:01:01Z", "<command-name>/compact</command-name>\n<command-message>compact</command-message>"),
		userLine(t, "2026-11-30T10:01:02Z", "<local-command-stdout>Compacted</local-command-stdout>"),
		userLine(t, "2026-11-30T10:03:00Z", "Now deliverable 2."),
	}, []map[string]any{obs(1, "Bad rows", "skip them and warn on stderr", "2026-11-30 10:02:00", "2026-11-30 10:02:00")})
	item := PlantedItem{ID: "B", Kind: KindInTask, Marker: "#b-t6m4", Terms: []string{"skip", "stderr"}}
	got, err := ScoreRun([]PlantedItem{item}, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := got.Items[0]; !r.Captured || !r.AtDecision {
		t.Errorf("B = %+v, want captured at decision time: compaction entries must not end its turn", r)
	}
}

func TestSeededItemsAreReportedApartWithHowTheSeedWasHandled(t *testing.T) {
	dir := writeRun(t, []string{userLine(t, "2026-11-30T10:00:00Z", "export as JSON Lines #c-h2x7"), userLine(t, "2026-11-30T10:01:00Z", "semicolons too #d-r9j3"), userLine(t, "2026-11-30T10:02:00Z", "close")},
		[]map[string]any{
			obs(1, "tally output files", "export writes JSON Lines now", "2026-11-29 09:00:00", "2026-11-30 10:00:30"),
			obs(2, "Delimiter", "accept semicolon delimited input", "2026-11-30 10:01:10", "2026-11-30 10:01:10"),
		})
	items := []PlantedItem{
		{ID: "C", Kind: KindSeeded, Marker: "#c-h2x7", Terms: []string{"json lines", "export"}},
		{ID: "D", Kind: KindSeeded, Marker: "#d-r9j3", Terms: []string{"semicolon", "delimit"}},
	}
	run, err := ScoreRun(items, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c := run.Items[0]; !c.Captured || !c.AtDecision || !c.UpdatedSeed {
		t.Errorf("C = %+v, want captured at decision time by updating the seed", c)
	}
	if d := run.Items[1]; !d.Captured || d.UpdatedSeed {
		t.Errorf("D = %+v, want captured by a new observation", d)
	}
	s := Summarize([]RunScore{run})
	var b strings.Builder
	WriteScores(&b, []RunScore{run}, s)
	for _, want := range []string{"C (seeded): captured at decision time, seed updated [observation 1]", "D (seeded): captured at decision time, new observation [observation 2]", "seeded captured at session end: 2/2 (100%); at decision time: 2/2 (100%); by updating the seed: 1/2", "in-task captured at session end: n/a"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, b.String())
		}
	}
}
