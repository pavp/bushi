package zones

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecordStoresAChangeOnceAndLogsEveryObservation(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	obs := func(used int, z Zone) Observation {
		return Observation{Time: now, Session: "s1", Used: used, Window: Window{Tokens: 1_000_000, Source: "env"}, Zone: z}
	}
	steps := []struct {
		o       Observation
		changed bool
	}{
		{obs(50_000, Normal), true},
		{obs(60_000, Normal), false},
		{obs(110_000, Elevated), true},
		{obs(120_000, Elevated), false},
	}
	for i, s := range steps {
		changed, err := Record(dir, s.o)
		if err != nil || changed != s.changed {
			t.Fatalf("step %d: changed = %v, %v; want %v", i, changed, err, s.changed)
		}
	}
	if z, ok := Current(dir, "s1"); !ok || z != Elevated {
		t.Errorf("Current = %s, %v; want elevated", z, ok)
	}
	data, err := os.ReadFile(LogPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != len(steps) || !strings.Contains(lines[2], `"zone":"elevated"`) || !strings.Contains(lines[2], `"changed":true`) || !strings.Contains(lines[3], `"changed":false`) || !strings.Contains(lines[0], `"used":50000`) {
		t.Errorf("zone log:\n%s", data)
	}
}

func TestTakeDeliversEachZoneChangeOnce(t *testing.T) {
	dir := t.TempDir()
	rec := func(used int, z Zone) {
		t.Helper()
		if _, err := Record(dir, Observation{Time: time.Now(), Session: "s1", Used: used, Window: Window{Tokens: 1_000_000}, Zone: z}); err != nil {
			t.Fatal(err)
		}
	}
	rec(50_000, Normal)
	if r, ok := TakePending(dir, "s1"); ok {
		t.Errorf("a session's first normal zone is news: %+v", r)
	}
	rec(110_000, Elevated)
	if r, ok := TakePending(dir, "s1"); ok {
		t.Errorf("zone elevated is news: %+v", r)
	}
	rec(160_000, High)
	rec(170_000, High)
	want := Reading{Zone: High, Used: 160_000, Window: 1_000_000}
	if r, ok := TakePending(dir, "s1"); !ok || r != want {
		t.Errorf("TakePending = %+v, %v; want %+v", r, ok, want)
	}
	if r, ok := TakePending(dir, "s1"); ok {
		t.Errorf("delivered twice: %+v", r)
	}
	rec(60_000, Normal)
	if r, ok := TakePending(dir, "s1"); !ok || r.Zone != Normal {
		t.Errorf("TakePending = %+v, %v; want normal", r, ok)
	}
	if _, ok := TakePending(dir, "none"); ok {
		t.Error("an unknown session has a zone")
	}
}

func TestTellUserTellsAChangeOnceAndLeavesItPending(t *testing.T) {
	dir := t.TempDir()
	rec := func(used int, z Zone) {
		t.Helper()
		if _, err := Record(dir, Observation{Time: time.Now(), Session: "s1", Used: used, Window: Window{Tokens: 200_000}, Zone: z}); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		used int
		zone Zone
	}{{120_000, High}, {170_000, Critical}} {
		rec(step.used, step.zone)
		want := Reading{Zone: step.zone, Used: step.used, Window: 200_000}
		if r, ok := TellUser(dir, "s1"); !ok || r != want {
			t.Errorf("TellUser = %+v, %v; want %+v", r, ok, want)
		}
		if r, ok := TellUser(dir, "s1"); ok {
			t.Errorf("told twice: %+v", r)
		}
		want.Told = true
		if r, ok := TakePending(dir, "s1"); !ok || r != want {
			t.Errorf("TakePending = %+v, %v; want %+v", r, ok, want)
		}
	}
	rec(120_000, High)
	TakePending(dir, "s1")
	if r, ok := TellUser(dir, "s1"); ok {
		t.Errorf("a delivered change was told: %+v", r)
	}
}

func TestResetDropsOnlyTheSessionsReading(t *testing.T) {
	dir := t.TempDir()
	for _, session := range []string{"s1", "s2"} {
		if _, err := Record(dir, Observation{Time: time.Now(), Session: session, Used: 160_000, Window: Window{Tokens: 200_000}, Zone: High}); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := Reset(dir, "s1"); err != nil {
			t.Fatal(err)
		}
	}
	if z, ok := Current(dir, "s1"); ok {
		t.Errorf("Current = %s after Reset", z)
	}
	if r, ok := TakePending(dir, "s1"); ok {
		t.Errorf("TakePending = %+v after Reset", r)
	}
	if z, _ := Current(dir, "s2"); z != High {
		t.Errorf("another session's zone = %q, want high", z)
	}
	if err := Reset(dir, "../zones/s2"); err == nil {
		t.Error("a session id with a path accepted")
	}
}

func TestZoneLogRotatesPast4MiB(t *testing.T) {
	dir := t.TempDir()
	o := Observation{Time: time.Now(), Session: "s1", Window: Window{Tokens: 1_000_000}, Zone: Normal}
	if _, err := Record(dir, o); err != nil {
		t.Fatal(err)
	}
	fill := func(size int) {
		t.Helper()
		if err := os.WriteFile(LogPath(dir), []byte(strings.Repeat("x", size)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fill(2 << 20)
	if _, err := Record(dir, o); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(LogPath(dir) + ".1"); !os.IsNotExist(err) {
		t.Errorf("a 2 MiB log rotated: %v", err)
	}
	fill(4<<20 + 1)
	if _, err := Record(dir, o); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(LogPath(dir)); err != nil || info.Size() > 1<<10 {
		t.Errorf("a log past 4 MiB was not rotated: %v", err)
	}
	if _, err := os.Stat(LogPath(dir) + ".1"); err != nil {
		t.Errorf("no rotated copy: %v", err)
	}
}

func TestRecordRestartsOnUnreadableState(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bushi", "zones"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bushi", "zones", "s1.json"), []byte("{garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := Record(dir, Observation{Time: time.Now(), Session: "s1", Used: 10, Window: Window{Tokens: 1_000_000}, Zone: Normal})
	if err != nil || !changed {
		t.Errorf("changed = %v, %v; want a fresh state", changed, err)
	}
	if _, err := Record(dir, Observation{Time: time.Now(), Session: "../x", Zone: Normal}); err == nil {
		t.Error("a session id with a path accepted")
	}
}

func TestTheLogMarksOnlyAnAssumedWindow(t *testing.T) {
	dir := t.TempDir()
	for _, w := range []Window{{Tokens: 400_000, Source: "env"}, {Tokens: 967_000, Source: "bushi thresholds.autoCompactWindowTokensK", Assumed: true}} {
		if _, err := Record(dir, Observation{Time: time.Now(), Session: "s1", Used: 10, Window: w, Zone: Normal}); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(LogPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || strings.Contains(lines[0], "assumed") || !strings.Contains(lines[1], `"assumed":true`) {
		t.Errorf("zone log:\n%s", data)
	}
}
