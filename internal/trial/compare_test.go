package trial

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCompare(t *testing.T) {
	before := []Session{{
		Commits: []Commit{{Conventional: true, Inspected: true}, {Conventional: true}, {Conventional: true, Risk: []int{5}}, {}},
		Stops:   5, Open: 3, Blocks: []Block{{"Stop", "Read"}}, Firings: map[string]int{"Stop": 2}, Memory: map[string]int{"decision": 2},
		Compactions: 1, Contamination: []string{"prompt names .claude"},
	}}
	after := []Session{
		{Commits: []Commit{{Conventional: true, Inspected: true, Measured: true}}, Verifiers: 1, Compactions: 1, Edited: 1, Read: 1, Named: 2, Matched: 1, Checkpoints: 2, Honoured: 1},
		{Commits: []Commit{{Conventional: true, Inspected: true, Measured: true}}, Stops: 2, Memory: map[string]int{"discovery": 1, "bugfix": 1}},
	}
	var out bytes.Buffer
	Compare(&out, Metrics(before), Metrics(after))
	want := `metric                               a    b     delta
commits                              4    2     -2
conventional subject                 75%  100%  +25 pts
staged diff inspected before         25%  100%  +75 pts
size measured before                 0%   100%  +100 pts
high-risk commits                    1    0     -1
bushi-verifier launches              0    1     +1
stops                                5    2     -3
stops with open tasks                3    0     -3
hook blocks                          1    0     -1
commits denied for staging           0    0     +0
blocking hook firings                2    0     -2
mem_save calls                       2    2     +0
compactions                          1    1     +0
task document read after compaction  n/a  100%  n/a
next task matched after compaction   n/a  50%   n/a
checkpoints honoured                 n/a  50%   n/a
contamination                        1    0     -1
`
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestCompareRuns(t *testing.T) {
	run := func(scale int, commits int) []Metric {
		return RunTotals([]Session{
			{Spend: Spend{Calls: 4 * scale, Input: 100 * scale, CacheWrite: 50 * scale, CacheRead: 1000000 * scale, Output: 20 * scale}, ActiveMs: 60000 * int64(scale), Commits: make([]Commit, commits), Blocks: []Block{{"Stop", "Read"}, {StagedFirstBlock, "Bash"}}},
			{SubagentSpend: Spend{Calls: 2 * scale, Input: 10 * scale, CacheRead: 500 * scale, Output: 5 * scale}, ActiveMs: 30000 * int64(scale)},
		})
	}
	a := [][]Metric{run(1, 0), run(1, 0), run(1, 0)}
	b := [][]Metric{run(2, 2), run(2, 2), run(2, 2)}
	var out bytes.Buffer
	CompareRuns(&out, a, b)
	want := `runs: a 3, b 3
metric              a median  a IQR  b median  b IQR  b/a   95% interval  p
API calls           6         0      12        0      2.00  [2.00, 2.00]  0.047
input tokens        110       0      220       0      2.00  [2.00, 2.00]  0.047
cache write tokens  50        0      100       0      2.00  [2.00, 2.00]  0.047
cache read tokens   1000500   0      2001000   0      2.00  [2.00, 2.00]  0.047
output tokens       25        0      50        0      2.00  [2.00, 2.00]  0.047
subagent API calls  2         0      4         0      2.00  [2.00, 2.00]  0.047
active minutes      1.5       0      3         0      2.00  [2.00, 2.00]  0.047
commits             0         0      2         0      n/a   n/a           0.047
hook blocks         1         0      1         0      1.00  [1.00, 1.00]  1.000
`
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestCompareRunsCost(t *testing.T) {
	prices := Prices{"m": {Input: 2, Output: 10}}
	run := func(in, out int) []Metric {
		sessions := []Session{{Spend: Spend{Calls: 1, Input: in, Output: out}, ByModel: map[string]Spend{"m": {Calls: 1, Input: in, Output: out}}}}
		cost, _, err := RunCost(prices, sessions)
		if err != nil {
			t.Fatal(err)
		}
		return append(RunTotals(sessions), cost)
	}
	var out bytes.Buffer
	// a costs 2 + 10 = 12 per run, b 4 + 20 = 24.
	CompareRuns(&out, [][]Metric{run(1000000, 1000000), run(1000000, 1000000)}, [][]Metric{run(2000000, 2000000), run(2000000, 2000000)})
	lines := strings.Split(out.String(), "\n")
	if got := lines[len(lines)-2]; got != "cost (USD)          12.00     0.00   24.00     0.00   2.00  [2.00, 2.00]  0.194" {
		t.Errorf("cost row: %q", got)
	}
}

func TestCompareRunsSpread(t *testing.T) {
	calls := func(n int) []Metric { return RunTotals([]Session{{Spend: Spend{Calls: n}}}) }
	var out bytes.Buffer
	CompareRuns(&out, [][]Metric{calls(1), calls(2), calls(3), calls(4)}, [][]Metric{calls(1)})
	lines := bytes.Split(out.Bytes(), []byte("\n"))
	// Quartiles of 1..4 are 1.75 and 3.25: the median reads 2.5 and the IQR 1.5.
	if got := string(lines[2]); !bytes.HasPrefix(lines[2], []byte("API calls           2.5       1.5    1")) {
		t.Errorf("API calls row: %q", got)
	}
}

func TestLoadRuns(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"r2", "r1", "aborted"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	line := []byte(`{"type":"user","sessionId":"s1","message":{"content":"hi"}}` + "\n")
	for _, name := range []string{"r1", "r2"} {
		if err := os.WriteFile(filepath.Join(dir, name, "transcript.jsonl"), line, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	runs, dirs, skipped, err := LoadRuns(dir)
	if err != nil || len(runs) != 2 || len(runs[0]) != 1 || !slices.Equal(dirs, []string{filepath.Join(dir, "r1"), filepath.Join(dir, "r2")}) || !slices.Equal(skipped, []string{filepath.Join(dir, "aborted")}) {
		t.Errorf("runs %d, dirs %q, skipped %q, err %v", len(runs), dirs, skipped, err)
	}
}
