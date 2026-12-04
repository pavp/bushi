package install

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/globalrecord"
)

func TestThePreviousModeIsOnDiskBeforeSetupRuns(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	var seen string
	fake := &fakeEngram{present: true, mode: "full", onSetup: func() {
		r, _ := globalrecord.Load(opts.RecordDir)
		seen = r.Engram.PreviousProtocolMode["claude-code"]
	}}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if seen != "full" {
		t.Errorf("record held %q when setup ran, want full", seen)
	}
}

func TestDryRunOfAConvergedInstallPlansNoSetup(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	fake := &fakeEngram{present: true, mode: "full", onSetup: func() { writePluginRegistry(t, opts.Adapter.ConfigDir()) }}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	opts.Out, opts.DryRun = &out, true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "install would run") {
		t.Errorf("dry run plans a setup the real run skips:\n%s", out.String())
	}
}
