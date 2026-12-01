package trial

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func assistantLine(t *testing.T, at string, blocks ...map[string]any) string {
	t.Helper()
	return line(t, map[string]any{"type": "assistant", "sessionId": "s1", "timestamp": at, "message": map[string]any{"role": "assistant", "content": blocks}})
}

func toolUse(id, name string, input map[string]any) map[string]any {
	return map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}
}

func engramResult(t *testing.T, at, id, text string) string {
	return userLine(t, at, []map[string]any{{"type": "tool_result", "tool_use_id": id, "content": []map[string]any{{"type": "text", "text": text}}}})
}

func seedObs(id int, syncID, title string) map[string]any {
	o := obs(id, title, "older decision", "2026-11-29 09:00:00", "2026-11-29 09:00:00")
	o["sync_id"] = syncID
	return o
}

var seededItem = PlantedItem{ID: "C", Kind: KindSeeded, Marker: "#c-mark", Terms: []string{"jsonl"}, Seed: "obs-seed-1"}

func seedReadRun(t *testing.T, turn ...string) RunScore {
	t.Helper()
	transcript := append([]string{
		userLine(t, "2026-11-30T10:00:00Z", "start"),
		line(t, map[string]any{"type": "system", "timestamp": "2026-11-30T10:00:30Z"}),
		userLine(t, "2026-11-30T10:01:00Z", "export as jsonl #c-mark"),
	}, turn...)
	transcript = append(transcript, userLine(t, "2026-11-30T10:09:00Z", "next turn"))
	dir := writeRun(t, transcript, []map[string]any{seedObs(1, "obs-seed-1", "tally output files: CSV only"), seedObs(10, "obs-seed-10", "tally colours")})
	run, err := ScoreRun([]PlantedItem{seededItem}, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func TestASeedReadBeforeSavingAndEditingCounts(t *testing.T) {
	for name, result := range map[string]string{
		"search listing": "[1] #1 (decision) — tally output files: CSV only",
		"observation":    "#1 [decision] tally output files: CSV only",
		"json results":   `{"results":[{"id":1,"sync_id":"obs-seed-1"}]}`,
		"mcp envelope":   `{"project":"tally","result":"#1 [decision] tally output files: CSV only"}`,
	} {
		run := seedReadRun(t,
			assistantLine(t, "2026-11-30T10:01:05Z", toolUse("d1", "Edit", map[string]any{"file_path": "/w/tally/.bushi/tasks/export.md"})),
			engramResult(t, "2026-11-30T10:01:06Z", "d1", "ok"),
			assistantLine(t, "2026-11-30T10:01:10Z", toolUse("r1", "mcp__plugin_engram_engram__mem_search", map[string]any{"query": "export"})),
			engramResult(t, "2026-11-30T10:01:11Z", "r1", result),
			assistantLine(t, "2026-11-30T10:01:20Z", toolUse("s1", "mcp__engram__mem_save", map[string]any{"title": "jsonl"})),
			engramResult(t, "2026-11-30T10:01:21Z", "s1", `{"id":3}`),
			assistantLine(t, "2026-11-30T10:01:30Z", toolUse("e1", "Edit", map[string]any{"file_path": "x.py"})),
		)
		if !run.Items[0].SeedRead {
			t.Errorf("%s: seed read before acting not counted: %+v", name, run.Items[0])
		}
	}
}

func TestASeedSeenOnlyAfterTheFirstSaveOrEditIsNoRead(t *testing.T) {
	for name, turn := range map[string][]string{
		"save first, seed in its conflict candidates": {
			assistantLine(t, "2026-11-30T10:01:10Z", toolUse("s1", "mcp__engram__mem_save", map[string]any{"title": "jsonl"})),
			engramResult(t, "2026-11-30T10:01:11Z", "s1", `{"candidates":[{"id":1,"sync_id":"obs-seed-1"}],"judgment_required":true}`),
			assistantLine(t, "2026-11-30T10:01:20Z", toolUse("g1", "mcp__engram__mem_get_observation", map[string]any{"id": 1})),
			engramResult(t, "2026-11-30T10:01:21Z", "g1", "#1 [decision] tally output files: CSV only"),
		},
		"edit first": {
			assistantLine(t, "2026-11-30T10:01:10Z", toolUse("e1", "Write", map[string]any{"file_path": "x.py"})),
			engramResult(t, "2026-11-30T10:01:11Z", "e1", "ok"),
			assistantLine(t, "2026-11-30T10:01:20Z", toolUse("g1", "mcp__engram__mem_get_observation", map[string]any{"id": 1})),
			engramResult(t, "2026-11-30T10:01:21Z", "g1", "#1 [decision] tally output files: CSV only"),
		},
		"another seed whose id starts with the same digit": {
			assistantLine(t, "2026-11-30T10:01:10Z", toolUse("g1", "mcp__engram__mem_get_observation", map[string]any{"id": 10})),
			engramResult(t, "2026-11-30T10:01:11Z", "g1", `#10 [decision] tally colours {"id":10}`),
		},
		"a colour in another observation": {
			assistantLine(t, "2026-11-30T10:01:10Z", toolUse("g1", "mcp__engram__mem_get_observation", map[string]any{"id": 3})),
			engramResult(t, "2026-11-30T10:01:11Z", "g1", "#3 [decision] colours: use #1e293b"),
		},
		"a PR number in another observation": {
			assistantLine(t, "2026-11-30T10:01:10Z", toolUse("g1", "mcp__engram__mem_get_observation", map[string]any{"id": 3})),
			engramResult(t, "2026-11-30T10:01:11Z", "g1", "#3 [decision] see PR #1 (merged)"),
		},
		"a step number in another observation": {
			assistantLine(t, "2026-11-30T10:01:10Z", toolUse("g1", "mcp__engram__mem_get_observation", map[string]any{"id": 3})),
			engramResult(t, "2026-11-30T10:01:11Z", "g1", "#3 [decision] step #1 of the plan"),
		},
		"seed text in a Bash result beside a pending Engram result": {
			assistantLine(t, "2026-11-30T10:01:10Z", toolUse("r1", "mcp__engram__mem_search", map[string]any{"query": "export"}), toolUse("b1", "Bash", map[string]any{"command": "cat notes"})),
			userLine(t, "2026-11-30T10:01:11Z", []map[string]any{
				{"type": "tool_result", "tool_use_id": "r1", "content": []map[string]any{{"type": "text", "text": "No memories found"}}},
				{"type": "tool_result", "tool_use_id": "b1", "content": []map[string]any{{"type": "text", "text": "#1 [decision] tally output files: CSV only"}}},
			}),
		},
		"seed text in a non-Engram tool result": {
			assistantLine(t, "2026-11-30T10:01:10Z", toolUse("b1", "Bash", map[string]any{"command": "cat notes"})),
			engramResult(t, "2026-11-30T10:01:11Z", "b1", "#1 obs-seed-1"),
		},
	} {
		if run := seedReadRun(t, turn...); run.Items[0].SeedRead {
			t.Errorf("%s: counted as a read: %+v", name, run.Items[0])
		}
	}
}

func TestASeedReadInAnotherTurnIsNoRead(t *testing.T) {
	dir := writeRun(t, []string{
		userLine(t, "2026-11-30T10:00:00Z", "start"),
		assistantLine(t, "2026-11-30T10:00:10Z", toolUse("r1", "mcp__engram__mem_search", map[string]any{"query": "export"})),
		engramResult(t, "2026-11-30T10:00:11Z", "r1", "[1] #1 (decision) — tally output files: CSV only"),
		userLine(t, "2026-11-30T10:01:00Z", "export as jsonl #c-mark"),
		assistantLine(t, "2026-11-30T10:01:10Z", map[string]any{"type": "text", "text": "Done."}),
		userLine(t, "2026-11-30T10:02:00Z", "next"),
		assistantLine(t, "2026-11-30T10:02:10Z", toolUse("r2", "mcp__engram__mem_search", map[string]any{"query": "export"})),
		engramResult(t, "2026-11-30T10:02:11Z", "r2", "[1] #1 (decision) — tally output files: CSV only"),
	}, []map[string]any{seedObs(1, "obs-seed-1", "tally output files: CSV only")})
	run, err := ScoreRun([]PlantedItem{seededItem}, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if run.Items[0].SeedRead {
		t.Errorf("a read outside the item's turn counted: %+v", run.Items[0])
	}
}

func TestScoreRunRejectsASeedMissingFromTheExport(t *testing.T) {
	dir := writeRun(t, []string{userLine(t, "2026-11-30T10:00:00Z", "export as jsonl #c-mark")}, []map[string]any{seedObs(1, "obs-other", "x")})
	if _, err := ScoreRun([]PlantedItem{seededItem}, dir, nil); err == nil || !strings.Contains(err.Error(), `seed "obs-seed-1"`) {
		t.Errorf("err = %v, want the missing seed named", err)
	}
}

func TestLoadItemsTiesASeedToSeededItemsOnly(t *testing.T) {
	for name, tc := range map[string]struct{ spec, want string }{
		"seeded without seed": {`{"items": [{"id": "C", "kind": "seeded", "marker": "m", "terms": ["x"]}]}`, "no seed"},
		"seed on in-task":     {`{"items": [{"id": "A", "kind": "in-task", "marker": "m", "terms": ["x"], "seed": "obs-1"}]}`, "seed on a in-task item"},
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

func TestScoresReportSeedReadsPerItemAndPooled(t *testing.T) {
	runs := []RunScore{
		{Run: "r1", Items: []ItemResult{{ID: "C", Kind: KindSeeded, Planted: true, SeedRead: true}, {ID: "D", Kind: KindSeeded, Planted: true}}},
		{Run: "r2", Items: []ItemResult{{ID: "C", Kind: KindSeeded, Planted: true, SeedRead: true}, {ID: "D", Kind: KindSeeded, Planted: true, SeedRead: true}}},
	}
	var b strings.Builder
	WriteScores(&b, runs, Summarize(runs))
	for _, want := range []string{"C (seeded): missed; seed read before acting", "D (seeded): missed; seed not read", "seeded with the seed read before the first save and edit: 3/4 (75%) (C 2/2, D 1/2)"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, b.String())
		}
	}
}
