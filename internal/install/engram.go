package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

const setupTimeout = 5 * time.Minute

// engramOn also needs the runtime to have an Engram setup; one without it gets no Engram step at all.
func engramOn(opts Options, memory bool) bool {
	return memory && opts.Engram.Run != nil && len(opts.Adapter.EngramSetup("engram")) > 0
}

func planEngram(opts Options, memory bool, m *manifest.Manifest) {
	if !engramOn(opts, memory) {
		return
	}
	ctx := context.Background()
	b := detectEngram(ctx, opts)
	if b.Status != engram.Missing {
		mode, _ := protocolMode(ctx, opts, b.Path)
		if !setupCurrent(opts, b, m, mode) {
			fmt.Fprintf(opts.Out, "install would run: %s\n", strings.Join(opts.Adapter.EngramSetup(b.Path), " "))
		}
		return
	}
	how := "a checksum-verified download into " + binDir(opts)
	if _, err := opts.Engram.LookPath("brew"); err == nil {
		how = "brew install " + engram.Formula
	}
	fmt.Fprintf(opts.Out, "engram is not on PATH; install would add it with %s\n", how)
}

func binDir(opts Options) string { return engram.BinDir(opts.RecordDir) }

// detectEngram looks on PATH, then in Bushi's bin directory, so an engram downloaded there earlier is reused.
func detectEngram(ctx context.Context, opts Options) engram.Binary {
	b := engram.Detect(ctx, opts.Engram.Run, opts.Engram.LookPath)
	if b.Status == engram.Missing && opts.RecordDir != "" {
		if d, ok := engram.Downloaded(ctx, opts.Engram.Run, binDir(opts)); ok {
			b = d
		}
	}
	return b.Needing(opts.Adapter.EngramFloor())
}

// ensureEngram never fails the install: every Engram problem is printed as a warning. It records
// ownership only for a binary it installed, so uninstall never removes one Bushi did not add.
func ensureEngram(opts Options, memory bool, m *manifest.Manifest, record *globalrecord.Record) {
	if !engramOn(opts, memory) {
		return
	}
	ctx := context.Background()
	b := detectEngram(ctx, opts)
	if b.Status == engram.Missing {
		a, err := engram.Acquire(ctx, opts.Engram, binDir(opts))
		if err != nil {
			fmt.Fprintf(opts.Out, "warning: could not install engram: %v; Bushi runs without memory until engram %s or later is on PATH\n", err, opts.Adapter.EngramFloor())
			return
		}
		b = a.Binary.Needing(opts.Adapter.EngramFloor())
		if record != nil {
			record.Engram.Binary = a.Owned
		}
		for _, n := range a.Notes {
			fmt.Fprintf(opts.Out, "warning: %s\n", n)
		}
	}
	if f := b.Finding(); f.Level != check.OK {
		fmt.Fprintf(opts.Out, "warning: %s\n", f.Text())
	}
	if b.Status != engram.Current && b.Status != engram.BelowFloor {
		return
	}
	mode, modeKnown := protocolMode(ctx, opts, b.Path)
	if setupCurrent(opts, b, m, mode) {
		return
	}
	if err := keepPreviousMode(opts, record, mode, modeKnown); err != nil {
		fmt.Fprintf(opts.Out, "warning: could not record the Engram protocol mode before changing it (%v); skipped engram setup\n", err)
		return
	}
	runSetup(ctx, opts, b, m)
}

func setupCurrent(opts Options, b engram.Binary, m *manifest.Manifest, mode string) bool {
	_, hasPlugin := opts.Adapter.EngramPlugin()
	return m.Engram != nil && m.Engram.SetupVersion == b.Version && hasPlugin && (mode == "slim" || !opts.Adapter.EngramSlim())
}

// keepPreviousMode saves the mode found before the first setup to disk before setup changes it, so a
// failure later in the run cannot lose it; it is never overwritten.
func keepPreviousMode(opts Options, record *globalrecord.Record, mode string, known bool) error {
	slug := opts.Adapter.RuntimeID()
	if record == nil || !known {
		return nil
	}
	if _, seen := record.Engram.PreviousProtocolMode[slug]; seen {
		return nil
	}
	if record.Engram.PreviousProtocolMode == nil {
		record.Engram.PreviousProtocolMode = map[string]string{}
	}
	record.Engram.PreviousProtocolMode[slug] = mode
	return globalrecord.Save(opts.RecordDir, record)
}

const modeTimeout = 5 * time.Second

// protocolMode reads the runtime's Engram protocol mode, which is global to the user, not per config
// directory; it is unknown for a runtime without the slim mode, so nothing records or restores it.
func protocolMode(ctx context.Context, opts Options, engramPath string) (string, bool) {
	if !opts.Adapter.EngramSlim() {
		return "", false
	}
	res, err := opts.Engram.Run(ctx, []string{engramPath, "protocol-mode", opts.Adapter.RuntimeID()}, modeTimeout)
	mode := strings.TrimSpace(string(res.Stdout))
	return mode, err == nil && mode != ""
}

// runSetup claims the plugin only when setup added it; a plugin already present stays the user's.
func runSetup(ctx context.Context, opts Options, b engram.Binary, m *manifest.Manifest) {
	_, hadPlugin := opts.Adapter.EngramPlugin()
	before := snapshotSetup(opts.Adapter)
	var absent []string
	for _, f := range opts.Adapter.EngramSetupFiles() {
		if _, err := os.Stat(f); errors.Is(err, fs.ErrNotExist) {
			absent = append(absent, f)
		}
	}
	if _, err := opts.Engram.Run(ctx, opts.Adapter.EngramSetup(b.Path), setupTimeout); err != nil {
		fmt.Fprintf(opts.Out, "warning: engram setup failed (%v); memory tools stay unavailable until it succeeds: run %s again\n", err, Command(opts.Adapter.RuntimeID()))
		return
	}
	if m.Engram == nil {
		m.Engram = &manifest.Engram{}
	}
	m.Engram.SetupVersion = b.Version
	if _, hasPlugin := opts.Adapter.EngramPlugin(); hasPlugin && !hadPlugin {
		m.Engram.PluginOwned = true
	}
	claimSetupKeys(opts.Adapter, before, m)
	for _, f := range absent {
		if _, err := os.Stat(f); err == nil && !slices.Contains(m.Engram.CreatedFiles, f) {
			m.Engram.CreatedFiles = append(m.Engram.CreatedFiles, f)
		}
	}
}
