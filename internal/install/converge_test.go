package install

import (
	"testing"
)

func setupCalls(f *fakeEngram) int {
	n := 0
	for _, c := range f.calls {
		if c == setupCall {
			n++
		}
	}
	return n
}

func TestTheFirstSetupRecordsThePreviousProtocolModeOnce(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	fake := &fakeEngram{present: true, mode: "full", onSetup: func() { writePluginRegistry(t, opts.Adapter.ConfigDir()) }}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if r := loadRecord(t, opts.RecordDir); r.Engram.PreviousProtocolMode["claude-code"] != "full" {
		t.Fatalf("previous mode = %v", r.Engram.PreviousProtocolMode)
	}
	other := setup(t)
	other.RecordDir, other.Engram = opts.RecordDir, opts.Engram
	if err := Install(other); err != nil {
		t.Fatal(err)
	}
	if r := loadRecord(t, opts.RecordDir); r.Engram.PreviousProtocolMode["claude-code"] != "full" {
		t.Errorf("a later install overwrote the previous mode: %v", r.Engram.PreviousProtocolMode)
	}
}

func TestAnUnreadableModeIsNotRecorded(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	fake := &fakeEngram{present: true}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if r := loadRecord(t, opts.RecordDir); len(r.Engram.PreviousProtocolMode) != 0 {
		t.Errorf("recorded %v from a failed read", r.Engram.PreviousProtocolMode)
	}
}

func TestConvergenceSkipsSetupOnlyWhenNothingChanged(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	fake := &fakeEngram{present: true, mode: "full", onSetup: func() { writePluginRegistry(t, opts.Adapter.ConfigDir()) }}
	opts.Engram = fake.deps()
	run := func() int {
		t.Helper()
		before := setupCalls(fake)
		if err := Install(opts); err != nil {
			t.Fatal(err)
		}
		return setupCalls(fake) - before
	}
	if run() != 1 {
		t.Fatal("first install did not run setup")
	}
	if n := run(); n != 0 {
		t.Errorf("unchanged install ran setup %d times", n)
	}
	fake.mode = "full"
	if run() != 1 {
		t.Error("a mode changed back to full did not re-run setup")
	}
	fake.version = "3.8.0"
	if run() != 1 {
		t.Error("a new engram version did not re-run setup")
	}
}
