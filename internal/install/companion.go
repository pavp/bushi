package install

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/manifest"
)

func planCompanions(opts Options, m *manifest.Manifest) {
	for _, c := range missingCompanions(opts) {
		fmt.Fprintf(opts.Out, "install would run: %s\n", strings.Join(c.Install, " "))
	}
	for _, c := range ownedCompanions(opts, m) {
		fmt.Fprintf(opts.Out, "install would run: %s\n", strings.Join(c.Update, " "))
	}
}

// ensureCompanions never fails the install: a failure is a warning. It adds the missing packages, updates
// those Bushi added and leaves the user's own alone.
func ensureCompanions(opts Options, m *manifest.Manifest) {
	if opts.Engram.Run == nil {
		return
	}
	missing, owned := missingCompanions(opts), ownedCompanions(opts, m)
	again := Command(opts.Adapter.RuntimeID())
	// Bushi's claim ends when the user removes or replaces its entry; a successful install below claims it again.
	m.Companions = slices.DeleteFunc(m.Companions, func(id string) bool {
		return !slices.ContainsFunc(owned, func(c manifest.Companion) bool { return c.ID == id })
	})
	for _, c := range missing {
		_, err := opts.Engram.Run(context.Background(), c.Install, setupTimeout)
		if err == nil && slices.ContainsFunc(missingCompanions(opts), func(still manifest.Companion) bool { return still.ID == c.ID }) {
			err = errors.New("the command succeeded but added no package")
		}
		if err != nil {
			fmt.Fprintf(opts.Out, "warning: could not install %s (%v); %s stay unavailable until it succeeds: run %s again\n", c.ID, err, c.Provides, again)
			continue
		}
		m.Companions = append(m.Companions, c.ID)
	}
	for _, c := range owned {
		if _, err := opts.Engram.Run(context.Background(), c.Update, setupTimeout); err != nil {
			fmt.Fprintf(opts.Out, "warning: could not update %s (%v); the installed version stays: run %s again\n", c.ID, err, again)
		}
	}
}

func missingCompanions(opts Options) []manifest.Companion {
	if opts.Engram.Run == nil {
		return nil
	}
	return slices.DeleteFunc(opts.Adapter.Companions(), func(c manifest.Companion) bool { return c.Present })
}

// ownedCompanions are the installed ones Bushi added and the user has not replaced.
func ownedCompanions(opts Options, m *manifest.Manifest) []manifest.Companion {
	if opts.Engram.Run == nil {
		return nil
	}
	return slices.DeleteFunc(opts.Adapter.Companions(), func(c manifest.Companion) bool {
		return !c.AsInstalled || !slices.Contains(m.Companions, c.ID)
	})
}

func planCompanionUninstall(opts Options, m *manifest.Manifest) {
	for _, c := range ownedCompanions(opts, m) {
		fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", "uninstall", c.ID, strings.Join(c.Remove, " "))
	}
}

// uninstallCompanions never fails the uninstall: a failure is a warning with the command to finish by hand.
func uninstallCompanions(opts Options, m *manifest.Manifest) {
	for _, c := range ownedCompanions(opts, m) {
		if _, err := opts.Engram.Run(context.Background(), c.Remove, pluginUninstallTimeout); err != nil {
			fmt.Fprintf(opts.Out, "warning: could not uninstall %s (%v); run: %s\n", c.ID, err, byHand(opts, c.Remove))
		}
	}
}
