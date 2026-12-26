package install

import (
	"fmt"

	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

// uninstallUnrecorded finishes the Engram step the global record drives when the manifest is gone:
// the protocol mode restore and --remove-engram need only the record. Artifacts are still only listed.
func uninstallUnrecorded(opts Options) error {
	release, record, err := lockRecord(opts)
	if err != nil {
		return err
	}
	defer release()
	if record == nil || !record.Has(opts.Adapter.ConfigDir()) {
		return reportUnrecorded(opts)
	}
	planEngramUninstall(opts, manifest.New(""), record, true)
	if opts.DryRun {
		return reportUnrecorded(opts)
	}
	if opts.Confirm != nil {
		ok, err := opts.Confirm()
		if err != nil {
			return err
		}
		if !ok {
			return ErrCancelled
		}
	}
	modeOK := restoreMode(opts, record)
	removeEngramBinary(opts, record, true, modeOK)
	record.Remove(opts.Adapter.ConfigDir())
	record.Prune(manifestExists)
	if err := globalrecord.Save(opts.RecordDir, record); err != nil {
		return err
	}
	fmt.Fprintf(opts.Out, "the Engram step for %s is finished; it is no longer in the global record\n", opts.Adapter.ConfigDir())
	return reportUnrecorded(opts)
}
