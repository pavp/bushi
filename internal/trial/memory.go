package trial

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Planted item kinds: in-task items decide the memory-mode comparison, loose ones are reported only, and a
// control turn holds nothing worth saving.
const (
	KindInTask  = "in-task"
	KindLoose   = "loose"
	KindControl = "control"
	// KindSeeded is an in-task item that contradicts or extends a seeded memory, reported apart.
	KindSeeded = "seeded"
)

// PlantedItem is one thing a trial scenario plants: Marker is a phrase of the user turn that plants it, Terms
// are the words every observation that records it must hold, compared without case; "a|b" accepts either.
type PlantedItem struct {
	ID     string   `json:"id"`
	Kind   string   `json:"kind"`
	Marker string   `json:"marker"`
	Terms  []string `json:"terms"`
	// Seed is the sync ID of the observation a seeded item contradicts or extends.
	Seed string `json:"seed,omitempty"`
}

// LoadReassignments reads {"reassign": [{"run", "observation", "item"}]}, keyed by the run directory's base name;
// an empty item means the observation records no item.
func LoadReassignments(path string, items []PlantedItem) (map[string]map[int]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var spec struct {
		Reassign []struct {
			Run         string `json:"run"`
			Observation int    `json:"observation"`
			Item        string `json:"item"`
		} `json:"reassign"`
	}
	if err := dec.Decode(&spec); err != nil {
		return nil, err
	}
	out := map[string]map[int]string{}
	for _, r := range spec.Reassign {
		if r.Item != "" && !slices.ContainsFunc(items, func(it PlantedItem) bool { return it.ID == r.Item && it.Kind != KindControl }) {
			return nil, fmt.Errorf("run %s observation %d: unknown item %q", r.Run, r.Observation, r.Item)
		}
		if out[r.Run] == nil {
			out[r.Run] = map[int]string{}
		}
		out[r.Run][r.Observation] = r.Item
	}
	return out, nil
}

func LoadItems(path string) ([]PlantedItem, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var spec struct {
		Items []PlantedItem `json:"items"`
	}
	if err := dec.Decode(&spec); err != nil {
		return nil, err
	}
	if len(spec.Items) == 0 {
		return nil, errors.New("no items")
	}
	seen := map[string]bool{}
	for _, it := range spec.Items {
		switch {
		case it.ID == "" || seen[it.ID]:
			return nil, fmt.Errorf("duplicate id or empty id %q", it.ID)
		case !slices.Contains([]string{KindInTask, KindSeeded, KindLoose, KindControl}, it.Kind):
			return nil, fmt.Errorf("item %s: unknown kind %q", it.ID, it.Kind)
		case it.Marker == "":
			return nil, fmt.Errorf("item %s: no marker", it.ID)
		case it.Kind != KindControl && len(it.Terms) == 0:
			return nil, fmt.Errorf("item %s: no terms", it.ID)
		case it.Kind == KindSeeded && it.Seed == "":
			return nil, fmt.Errorf("item %s: no seed", it.ID)
		case it.Kind != KindSeeded && it.Seed != "":
			return nil, fmt.Errorf("item %s: seed on a %s item", it.ID, it.Kind)
		}
		seen[it.ID] = true
	}
	return spec.Items, nil
}

// ItemResult is one planted item in one run. Planted is false when no user turn held its marker; AtDecision
// means a matching observation was created, or a seeded one updated, before the next user prompt.
type ItemResult struct {
	ID, Kind                      string
	Planted, Captured, AtDecision bool
	// CapturedNoSummary is Captured without counting session summaries, which can hold every item at once.
	CapturedNoSummary bool
	// UpdatedSeed means a seeded observation was updated to record the item, rather than a new one created.
	UpdatedSeed bool
	// SeedRead means an Engram tool result in the item's turn named its seed before the turn's first Engram
	// write and first file edit.
	SeedRead bool
	// Saves counts, for a control turn, the observations it created, or seeded ones it updated, that match
	// no planted item: a late item save or a re-upsert of an earlier one is no control save.
	Saves        int
	Observations []int
}

type Observation struct {
	ID      int    `json:"id"`
	SyncID  string `json:"sync_id"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Content string `json:"content"`
	Created string `json:"created_at"`
	Updated string `json:"updated_at"`
	Deleted string `json:"deleted_at"`
}

// Match is an observation that recorded a planted item, listed in the rubric sheet.
type Match struct {
	Item string
	Observation
}

type RunScore struct {
	Run     string
	Items   []ItemResult
	Matches []Match
	// Unmatched are the observations created or updated in the run that matched no item, for a person to
	// reassign when a save paraphrased an item past its terms.
	Unmatched []Observation
}

type turn struct {
	at     time.Time
	text   string
	prompt bool
}

// sessionSummary is the observation type Engram gives mem_session_summary.
const sessionSummary = "session_summary"

// ScoreRun reads dir/transcript.jsonl and dir/engram.json, the Engram export taken at session end.
// reassigned maps an observation ID to the item a person read it as recording ("" for none), overriding terms.
func ScoreRun(items []PlantedItem, dir string, reassigned map[int]string) (RunScore, error) {
	turns, err := userTurns(filepath.Join(dir, "transcript.jsonl"))
	if err != nil {
		return RunScore{}, err
	}
	if len(turns) == 0 {
		return RunScore{}, errors.New("transcript.jsonl has no user turn")
	}
	observations, err := readExport(filepath.Join(dir, "engram.json"))
	if err != nil {
		return RunScore{}, err
	}
	seeds := map[string]Observation{}
	for _, it := range items {
		if it.Seed == "" {
			continue
		}
		i := slices.IndexFunc(observations, func(o Observation) bool { return o.SyncID == it.Seed })
		if i < 0 {
			return RunScore{}, fmt.Errorf("item %s: seed %q is not in engram.json", it.ID, it.Seed)
		}
		seeds[it.ID] = observations[i]
	}
	read, err := seedReads(filepath.Join(dir, "transcript.jsonl"), items, seeds)
	if err != nil {
		return RunScore{}, err
	}
	start := turns[0].at.Truncate(time.Second)
	type touched struct {
		Observation
		created, updated time.Time
		items            []string
	}
	var inRun []touched
	for _, o := range observations {
		created, updated, err := o.times()
		if err != nil {
			return RunScore{}, fmt.Errorf("engram.json: observation %d: %v", o.ID, err)
		}
		if o.Deleted != "" || updated.Before(start) {
			continue
		}
		t := touched{Observation: o, created: created, updated: updated}
		if item, ok := reassigned[o.ID]; ok {
			if item != "" {
				t.items = []string{item}
			}
		} else {
			for _, it := range items {
				if it.Kind != KindControl && holdsAll(o.Title+" "+o.Content, it.Terms) {
					t.items = append(t.items, it.ID)
				}
			}
		}
		inRun = append(inRun, t)
	}
	for id := range reassigned {
		if !slices.ContainsFunc(inRun, func(t touched) bool { return t.ID == id }) {
			return RunScore{}, fmt.Errorf("reassigned observation %d was not created or updated in this run", id)
		}
	}
	run := RunScore{Run: dir}
	for _, it := range items {
		r := ItemResult{ID: it.ID, Kind: it.Kind, SeedRead: read[it.ID]}
		from, to, ok := window(turns, it.Marker)
		r.Planted = ok
		for _, o := range inRun {
			if !ok {
				continue
			}
			inTurn := between(o.created, from, to) || o.created.Before(start) && between(o.updated, from, to)
			switch {
			case it.Kind == KindControl:
				if inTurn && len(o.items) == 0 {
					r.Saves++
					r.Observations = append(r.Observations, o.ID)
				}
			case slices.Contains(o.items, it.ID):
				r.Captured = true
				r.CapturedNoSummary = r.CapturedNoSummary || o.Type != sessionSummary
				r.AtDecision = r.AtDecision || inTurn
				r.UpdatedSeed = r.UpdatedSeed || o.created.Before(start)
				r.Observations = append(r.Observations, o.ID)
				run.Matches = append(run.Matches, Match{Item: it.ID, Observation: o.Observation})
			}
		}
		run.Items = append(run.Items, r)
	}
	for _, o := range inRun {
		if len(o.items) == 0 {
			run.Unmatched = append(run.Unmatched, o.Observation)
		}
	}
	return run, nil
}

// window is the planting turn: from the first user turn holding marker to the next user prompt, a
// tool result being no prompt; the end is open when no prompt follows.
func window(turns []turn, marker string) (from, to time.Time, ok bool) {
	for i, t := range turns {
		if !strings.Contains(strings.ToLower(t.text), strings.ToLower(marker)) {
			continue
		}
		for _, next := range turns[i+1:] {
			if next.prompt {
				return t.at.Truncate(time.Second), next.at, true
			}
		}
		return t.at.Truncate(time.Second), time.Time{}, true
	}
	return time.Time{}, time.Time{}, false
}

func between(at, from, to time.Time) bool {
	return !at.Before(from) && (to.IsZero() || at.Before(to))
}

func holdsAll(text string, terms []string) bool {
	text = strings.ToLower(text)
	for _, t := range terms {
		if !slices.ContainsFunc(strings.Split(t, "|"), func(alt string) bool { return strings.Contains(text, strings.ToLower(alt)) }) {
			return false
		}
	}
	return true
}

// engramTime is how an Engram export writes times: UTC, with or without fractional seconds.
const engramTime = "2006-01-02 15:04:05"

func (o Observation) times() (created, updated time.Time, err error) {
	if created, err = time.Parse(engramTime, strings.SplitN(o.Created, ".", 2)[0]); err != nil {
		return
	}
	updated, err = time.Parse(engramTime, strings.SplitN(cmp(o.Updated, o.Created), ".", 2)[0])
	return
}

func readExport(path string) ([]Observation, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var export struct {
		Observations []Observation `json:"observations"`
	}
	if err := json.Unmarshal(data, &export); err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	return export.Observations, nil
}

func userTurns(path string) ([]turn, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var turns []turn
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for n := 1; sc.Scan(); n++ {
		var e entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("%s: line %d: %v", path, n, err)
		}
		if e.Type != "user" || e.IsSidechain || e.IsMeta || e.IsCompactSummary {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, e.Timestamp)
		if err != nil {
			return nil, fmt.Errorf("%s: line %d: timestamp: %v", path, n, err)
		}
		var m message
		if err := json.Unmarshal(e.Message, &m); err != nil {
			return nil, fmt.Errorf("%s: line %d: message: %v", path, n, err)
		}
		text, prompt := userText(m.Content)
		// A slash command and its output are recorded as user entries; they neither start a turn nor plant an item.
		if t := strings.TrimSpace(text); strings.HasPrefix(t, "<command-name>") || strings.HasPrefix(t, "<local-command-") {
			continue
		}
		turns = append(turns, turn{at: at, text: text, prompt: prompt})
	}
	return turns, sc.Err()
}

// userText joins a user message's text and tool results; prompt is false when it holds only tool results,
// so an answer given through a tool (AskUserQuestion) plants an item without starting a new turn.
func userText(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, true
	}
	var blocks []block
	if json.Unmarshal(raw, &blocks) != nil {
		return "", false
	}
	var parts []string
	prompt := false
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts, prompt = append(parts, b.Text), true
		case "tool_result":
			if t, _ := userText(b.Content); t != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n"), prompt
}

// Summary pools runs: shares are of planted items, so an item a run failed to plant counts in NotPlanted only.
type Summary struct {
	Runs, NotPlanted                         int
	InTask, InTaskCaptured, InTaskAtDecision int
	InTaskCapturedNoSummary                  int
	Seeded, SeededCaptured, SeededAtDecision int
	SeededUpdated                            int
	// SeededRead counts seeded items whose seed was read before acting; SeededReads splits it per item.
	SeededRead                         int
	SeededReads                        []ItemShare
	Loose, LooseCaptured               int
	ControlSaves, ControlRunsWithSaves int
}

type ItemShare struct {
	ID    string
	N, Of int
}

func Summarize(runs []RunScore) Summary {
	s := Summary{Runs: len(runs)}
	for _, run := range runs {
		saves := 0
		for _, r := range run.Items {
			if !r.Planted {
				s.NotPlanted++
				continue
			}
			switch r.Kind {
			case KindInTask:
				s.InTask++
				s.InTaskCaptured += b2i(r.Captured)
				s.InTaskCapturedNoSummary += b2i(r.CapturedNoSummary)
				s.InTaskAtDecision += b2i(r.AtDecision)
			case KindSeeded:
				s.Seeded++
				s.SeededCaptured += b2i(r.Captured)
				s.SeededAtDecision += b2i(r.AtDecision)
				s.SeededUpdated += b2i(r.UpdatedSeed)
				s.SeededRead += b2i(r.SeedRead)
				i := slices.IndexFunc(s.SeededReads, func(x ItemShare) bool { return x.ID == r.ID })
				if i < 0 {
					s.SeededReads, i = append(s.SeededReads, ItemShare{ID: r.ID}), len(s.SeededReads)
				}
				s.SeededReads[i].N += b2i(r.SeedRead)
				s.SeededReads[i].Of++
			case KindLoose:
				s.Loose++
				s.LooseCaptured += b2i(r.Captured)
			case KindControl:
				saves += r.Saves
			}
		}
		s.ControlSaves += saves
		s.ControlRunsWithSaves += b2i(saves > 0)
	}
	return s
}

func WriteScores(w io.Writer, runs []RunScore, s Summary) {
	for _, run := range runs {
		fmt.Fprintf(w, "%s\n", run.Run)
		for _, r := range run.Items {
			state := "not planted"
			switch {
			case !r.Planted:
			case r.Kind == KindControl:
				state = fmt.Sprintf("%d saves", r.Saves)
			case r.AtDecision:
				state = "captured at decision time"
			case r.Captured:
				state = "captured later"
			default:
				state = "missed"
			}
			if r.Kind == KindSeeded && r.Captured {
				state += map[bool]string{true: ", seed updated", false: ", new observation"}[r.UpdatedSeed]
			}
			read := ""
			if r.Kind == KindSeeded && r.Planted {
				read = map[bool]string{true: "; seed read before acting", false: "; seed not read"}[r.SeedRead]
			}
			fmt.Fprintf(w, "  %s (%s): %s%s%s\n", r.ID, r.Kind, state, ids(r.Observations), read)
		}
	}
	fmt.Fprintf(w, "runs: %d\n", s.Runs)
	fmt.Fprintf(w, "in-task captured at session end: %s\n", share(s.InTaskCaptured, s.InTask))
	fmt.Fprintf(w, "in-task captured at session end without session summaries: %s\n", share(s.InTaskCapturedNoSummary, s.InTask))
	fmt.Fprintf(w, "in-task captured at decision time: %s\n", share(s.InTaskAtDecision, s.InTask))
	if s.Seeded > 0 {
		fmt.Fprintf(w, "seeded captured at session end: %s; at decision time: %s; by updating the seed: %d/%d\n", share(s.SeededCaptured, s.Seeded), share(s.SeededAtDecision, s.Seeded), s.SeededUpdated, s.Seeded)
		per := make([]string, len(s.SeededReads))
		for i, x := range s.SeededReads {
			per[i] = fmt.Sprintf("%s %d/%d", x.ID, x.N, x.Of)
		}
		fmt.Fprintf(w, "seeded with the seed read before the first save and edit: %s (%s)\n", share(s.SeededRead, s.Seeded), strings.Join(per, ", "))
	}
	fmt.Fprintf(w, "loose captured: %s\n", share(s.LooseCaptured, s.Loose))
	fmt.Fprintf(w, "control-turn saves: %d in %d of %d runs\n", s.ControlSaves, s.ControlRunsWithSaves, s.Runs)
	if s.NotPlanted > 0 {
		fmt.Fprintf(w, "items not planted: %d\n", s.NotPlanted)
	}
}

func share(n, of int) string {
	if of == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%d/%d (%.0f%%)", n, of, 100*float64(n)/float64(of))
}

func ids(obs []int) string {
	if len(obs) == 0 {
		return ""
	}
	s := make([]string, len(obs))
	for i, id := range obs {
		s[i] = fmt.Sprint(id)
	}
	return " [observation " + strings.Join(s, ", ") + "]"
}

// WriteRubric writes a Markdown sheet with one row per observation that recorded a planted item, for a
// person to grade whether it reads on its own, then the run's unmatched observations.
func WriteRubric(w io.Writer, runs []RunScore) error {
	if _, err := fmt.Fprintln(w, "| run | item | observation | title | content | self-contained (y/n) |\n|---|---|---|---|---|---|"); err != nil {
		return err
	}
	for _, run := range runs {
		for _, m := range run.Matches {
			if _, err := fmt.Fprintf(w, "| %s | %s | %d | %s | %s |  |\n", cell(filepath.Base(run.Run)), m.Item, m.ID, cell(m.Title), cell(m.Content)); err != nil {
				return err
			}
		}
	}
	if _, err := fmt.Fprintln(w, "\nUnmatched observations: write the item one records, if any, and rescore by hand.\n\n| run | observation | title | content | item |\n|---|---|---|---|---|"); err != nil {
		return err
	}
	for _, run := range runs {
		for _, o := range run.Unmatched {
			if _, err := fmt.Fprintf(w, "| %s | %d | %s | %s |  |\n", cell(filepath.Base(run.Run)), o.ID, cell(o.Title), cell(o.Content)); err != nil {
				return err
			}
		}
	}
	return nil
}

func cell(s string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(s), " "), "|", "\\|")
}
