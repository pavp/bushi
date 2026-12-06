package hooklog

import (
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAppendDenialsWritesOneLinePerDenial(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	old := Denial{Time: now.Add(-8 * 24 * time.Hour), Session: "s0", Event: "stop", Rule: "stop-risk-line"}
	if err := AppendDenials(dir, []Denial{old}); err != nil {
		t.Fatal(err)
	}
	two := []Denial{
		{Time: now, Session: "s1", Event: "pre-tool-use-bash", Rule: "commit-subject", AgentType: "bushi-writer"},
		{Time: now, Session: "s1", Event: "pre-tool-use-bash", Rule: "commit-risk-trailer", AgentType: "bushi-writer"},
	}
	if err := AppendDenials(dir, two); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(DenialsPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(data)), "\n"); len(lines) != 3 || lines[1] != `{"time":"2026-12-06T10:00:00Z","session":"s1","event":"pre-tool-use-bash","rule":"commit-subject","agent_type":"bushi-writer"}` {
		t.Errorf("ledger = %q", lines)
	}
	got, err := DenialsSince(dir, now.Add(-7*24*time.Hour))
	if err != nil || len(got) != 2 || got[0] != two[0] || got[1] != two[1] {
		t.Errorf("DenialsSince = %+v, %v; want the two recent denials", got, err)
	}
}

func TestDenialsSinceWithoutALedgerIsEmpty(t *testing.T) {
	ds, err := DenialsSince(t.TempDir(), time.Time{})
	if err != nil || len(ds) != 0 {
		t.Errorf("DenialsSince = %+v, %v", ds, err)
	}
}

func TestTheLedgerKeepsOneRotatedCopyUnderTheCap(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	d := Denial{Time: now, Session: strings.Repeat("s", 900), Event: "stop", Rule: "stop-risk-line"}
	for i := 0; i < 3*maxSize/1024; i++ {
		if err := AppendDenials(dir, []Denial{d}); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{DenialsPath(dir), DenialsPath(dir) + ".1"} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Size() > maxSize+1024 {
			t.Errorf("%s has %d bytes, over the cap", p, fi.Size())
		}
	}
	if _, err := os.Stat(DenialsPath(dir) + ".2"); !os.IsNotExist(err) {
		t.Errorf("a second rotated file exists: %v", err)
	}
	ds, err := DenialsSince(dir, time.Time{})
	if err != nil || len(ds) < maxSize/1024 {
		t.Errorf("DenialsSince read %d denials across both files, err %v", len(ds), err)
	}
}

func TestConcurrentAppendsKeepEveryLineWhole(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			two := []Denial{
				{Time: now, Session: "s1", Event: "pre-tool-use-bash", Rule: "commit-subject"},
				{Time: now, Session: "s1", Event: "pre-tool-use-bash", Rule: "commit-risk-trailer"},
			}
			if err := AppendDenials(dir, two); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	data, err := os.ReadFile(DenialsPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != 120 {
		t.Fatalf("ledger has %d lines; want 120", len(lines))
	}
	for i, line := range lines {
		var d Denial
		if err := json.Unmarshal([]byte(line), &d); err != nil {
			t.Errorf("line %d is not valid JSON: %q: %v", i+1, line, err)
		}
	}
}
