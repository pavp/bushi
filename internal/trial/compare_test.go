package trial

import (
	"bytes"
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
