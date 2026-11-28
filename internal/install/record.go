package install

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

const defaultGlobalLockWait = 5 * time.Second

var globalLockWait = defaultGlobalLockWait

// lockRecord takes the global lock, which always comes before the config directory's, and loads the
// record so a newer schema refuses before any write. A dry run, or a caller already holding the lock, reads it
// without locking; without a RecordDir there is none.
func lockRecord(opts Options) (release func(), r *globalrecord.Record, err error) {
	if opts.RecordDir == "" {
		return func() {}, nil, nil
	}
	if opts.DryRun || opts.RecordLocked {
		r, err = globalrecord.Load(opts.RecordDir)
		return func() {}, r, err
	}
	release, err = globalrecord.Lock(opts.RecordDir, globalLockWait)
	if err != nil {
		return nil, nil, err
	}
	if r, err = globalrecord.Load(opts.RecordDir); err != nil {
		release()
		return nil, nil, err
	}
	return release, r, nil
}

func manifestExists(configDir string) bool {
	_, err := os.Stat(manifest.Path(configDir))
	return err == nil
}

func recordInstall(opts Options, r *globalrecord.Record) error {
	if r == nil {
		return nil
	}
	r.Prune(manifestExists)
	r.Add(opts.Adapter.ConfigDir(), opts.Adapter.RuntimeID())
	return globalrecord.Save(opts.RecordDir, r)
}

func recordUninstall(opts Options, r *globalrecord.Record) error {
	if r == nil {
		return nil
	}
	r.Remove(opts.Adapter.ConfigDir())
	r.Prune(manifestExists)
	if err := globalrecord.Save(opts.RecordDir, r); err != nil {
		return err
	}
	reportRemaining(opts.Out, r, opts.BushiPath)
	return nil
}

func reportRemaining(out io.Writer, r *globalrecord.Record, bushiPath string) {
	if len(r.Installs) == 0 {
		fmt.Fprintf(out, "No Bushi install remains; you can remove the bushi binary: %s\n", bushiPath)
		return
	}
	fmt.Fprintln(out, "Bushi is still installed in:")
	for _, i := range r.Installs {
		fmt.Fprintf(out, "  %s\n", i.ConfigDir)
	}
}
