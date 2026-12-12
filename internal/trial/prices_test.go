package trial

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunCost(t *testing.T) {
	prices := Prices{
		"m1": {Input: 3, CacheWrite: 3.75, CacheRead: 0.3, Output: 15},
		"m2": {Input: 1, Output: 4},
	}
	sessions := []Session{
		{ByModel: map[string]Spend{"m1": {Calls: 3, Input: 1000000, CacheWrite: 2000000, CacheRead: 10000000, Output: 1000000}}},
		{ByModel: map[string]Spend{"m2": {Calls: 3, Input: 500000, Output: 500000, NoOutput: 2}}},
	}
	// m1: 3 + 7.5 + 3 + 15 = 28.5; m2: 0.5 + 2 = 2.5.
	m, noOutput, err := RunCost(prices, sessions)
	if err != nil || m != (Metric{"cost (USD)", 31, false}) || noOutput != 2 {
		t.Errorf("got %+v, no output %d, err %v", m, noOutput, err)
	}
}

func TestRunCostUnknownModel(t *testing.T) {
	_, _, err := RunCost(Prices{"m1": {}}, []Session{{ByModel: map[string]Spend{"m1": {}, "claude-x": {Calls: 1}}}})
	if err == nil || !strings.Contains(err.Error(), "claude-x") {
		t.Errorf("err %v", err)
	}
}

// Explorer spend is priced by model with RunCost's prices, launch by launch, and only bushi-explorer
// launches count: the session's other spend is left out.
func TestExplorerCost(t *testing.T) {
	prices := Prices{
		"m1": {Input: 3, CacheWrite: 3.75, CacheRead: 0.3, Output: 15},
		"m2": {Input: 1, Output: 4},
	}
	sessions := []Session{
		{
			ByModel:   map[string]Spend{"m1": {Calls: 9, Input: 9000000}},
			Explorers: []Launch{{ByModel: map[string]Spend{"m1": {Calls: 3, Input: 1000000, CacheWrite: 2000000, CacheRead: 10000000, Output: 1000000}}}},
		},
		{Explorers: []Launch{{ByModel: map[string]Spend{"m2": {Calls: 3, Input: 500000, Output: 500000}}}, {ByModel: map[string]Spend{"m2": {Calls: 1, Input: 1000000}}}}},
	}
	// m1: 3 + 7.5 + 3 + 15 = 28.5; m2: 0.5 + 2 + 1 = 3.5.
	m, err := ExplorerCost(prices, sessions)
	if err != nil || m != (Metric{"explorer cost (USD)", 32, false}) {
		t.Errorf("got %+v, err %v", m, err)
	}
	if m, err := ExplorerCost(prices, []Session{{ByModel: map[string]Spend{"m1": {Calls: 1, Input: 1000000}}}}); err != nil || m != (Metric{"explorer cost (USD)", 0, false}) {
		t.Errorf("no launch: got %+v, err %v", m, err)
	}
	if _, err := ExplorerCost(Prices{"m1": {}}, []Session{{Explorers: []Launch{{ByModel: map[string]Spend{"claude-x": {Calls: 1}}}}}}); err == nil || !strings.Contains(err.Error(), "claude-x") {
		t.Errorf("unknown model: err %v", err)
	}
}

func TestLoadPrices(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.json")
	if err := os.WriteFile(good, []byte(`{"m1": {"input": 3, "cache_write": 3.75, "cache_read": 0.3, "output": 15}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := LoadPrices(good)
	if err != nil || p["m1"] != (Price{3, 3.75, 0.3, 15}) {
		t.Errorf("good: %+v, err %v", p, err)
	}
	for name, body := range map[string]string{"truncated.json": `{"m1": {"input": 3`, "unknown-field.json": `{"m1": {"cache-read": 0.3}}`, "list.json": `[1, 2]`} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadPrices(path); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: err %v", name, err)
		}
	}
	missing := filepath.Join(dir, "missing.json")
	if _, err := LoadPrices(missing); err == nil || !strings.Contains(err.Error(), missing) {
		t.Errorf("missing: err %v", err)
	}
}
