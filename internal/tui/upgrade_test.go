package tui

import "testing"

func TestUpgradeLeavesTheTUIForTheUpgradeCommand(t *testing.T) {
	f := &fakeOps{}
	m := New(f)
	if m.UpgradeRequested() {
		t.Fatal("a new menu requests an upgrade")
	}
	m2, cmd := choose(t, m, "Upgrade")
	if !quits(cmd) || !m2.(Model).UpgradeRequested() {
		t.Fatalf("Upgrade: quit %v, requested %v; want both", quits(cmd), m2.(Model).UpgradeRequested())
	}
	if len(f.calls) != 0 {
		t.Errorf("Upgrade called %v inside the TUI; the upgrade runs after it exits", f.calls)
	}
	if m3, _ := press(t, New(f), "q"); m3.(Model).UpgradeRequested() {
		t.Error("q requests an upgrade")
	}
}
