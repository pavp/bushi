package install

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

const (
	brewUninstallTimeout = 5 * time.Minute
	otherToolsWarning    = "other tools using engram will break; Bushi cannot detect them all"
)

// removeBlocked names why --remove-engram cannot remove the binary, or returns "" when it may.
func removeBlocked(opts Options, record *globalrecord.Record) string {
	switch {
	case record == nil || record.Engram.Binary == nil:
		return "Bushi did not install it; remove it with the tool that installed it"
	case !lastInstall(opts, record):
		return "Bushi is still installed in other config directories; remove it after the last uninstall, or by hand: " + manualRemove(*record.Engram.Binary)
	}
	return ""
}

func manualRemove(b globalrecord.EngramBinary) string {
	if b.Method == globalrecord.MethodBrew {
		return "brew uninstall " + b.Formula
	}
	return "rm " + b.Path
}

func planRemoveEngram(opts Options, m *manifest.Manifest, record *globalrecord.Record) {
	if !opts.RemoveEngram || opts.Engram.Run == nil {
		return
	}
	if reason := removeBlocked(opts, record); reason != "" {
		fmt.Fprintf(opts.Out, "engram stays: %s\n", reason)
		return
	}
	owned := ownedPluginFile(m)
	if _, ok := opts.Adapter.EngramPlugin(); ok && !ownsPlugin(opts, m) && (owned == nil || keyAction(*owned) != "remove") {
		fmt.Fprintf(opts.Out, "engram stays: an Engram plugin Bushi cannot remove remains in %s\n", opts.Adapter.ConfigDir())
		return
	}
	b := record.Engram.Binary
	if err := checkBinary(opts, *b); err != nil {
		fmt.Fprintf(opts.Out, "engram stays: %v; to remove it: %s\n", err, manualRemove(*b))
		return
	}
	target := b.Path
	if b.Method == globalrecord.MethodBrew {
		target = "brew formula " + b.Formula
	}
	fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", "remove", "engram.binary", target)
	if mcp, _ := opts.Adapter.EngramMCP(); m.Engram == nil || m.Engram.MCP == nil {
		if obs, err := observe(mcp); err == nil && obs.Present {
			fmt.Fprintf(opts.Out, "note: %s has a direct mcpServers.engram entry that will point to a removed engram\n", mcp.File)
		}
	}
	fmt.Fprintln(opts.Out, otherToolsWarning)
}

// removeEngramBinary is the last Engram step: the plugin uninstall and the mode restore need the binary.
func removeEngramBinary(opts Options, record *globalrecord.Record, pluginOK, modeOK bool) {
	if !opts.RemoveEngram || opts.Engram.Run == nil {
		return
	}
	stays := func(reason string) { fmt.Fprintf(opts.Out, "engram stays: %s\n", reason) }
	// A blocked removal was already explained by the plan, which always runs first.
	if removeBlocked(opts, record) != "" {
		return
	}
	b := *record.Engram.Binary
	switch {
	case !pluginOK:
		stays("the Engram plugin could not be removed; to remove engram afterwards: " + manualRemove(b))
		return
	case !modeOK:
		stays("the protocol mode could not be restored; to remove engram afterwards: " + manualRemove(b))
		return
	}
	if _, ok := opts.Adapter.EngramPlugin(); ok {
		stays("an Engram plugin remains in " + opts.Adapter.ConfigDir() + "; to remove engram afterwards: " + manualRemove(b))
		return
	}
	var err error
	if b.Method == globalrecord.MethodBrew {
		err = brewUninstall(opts, b)
	} else {
		err = deleteDownload(b)
	}
	if err != nil {
		fmt.Fprintf(opts.Out, "warning: kept engram: %v; to remove it: %s\n", err, manualRemove(b))
		return
	}
	record.Engram.Binary = nil
	dataDir := "the engram data directory"
	if opts.Engram.ModeFile != "" {
		dataDir = filepath.Dir(opts.Engram.ModeFile)
	}
	fmt.Fprintf(opts.Out, "Engram memory data stays in %s; a running engram serve is left alive.\n", dataDir)
}

// checkBinary runs the checks removal runs again later, so the plan never promises a removal they refuse.
func checkBinary(opts Options, b globalrecord.EngramBinary) error {
	var err error
	if b.Method == globalrecord.MethodBrew {
		_, err = brewOwns(opts, b)
	} else {
		_, err = ownedDownload(b)
	}
	return err
}

// brewUninstall runs only while brewOwns holds; the tap stays and --zap is never used.
func brewUninstall(opts Options, b globalrecord.EngramBinary) error {
	brew, err := brewOwns(opts, b)
	if err != nil {
		return err
	}
	_, err = opts.Engram.Run(context.Background(), []string{brew, "uninstall", b.Formula}, brewUninstallTimeout)
	return err
}

// brewOwns returns brew's path while engram on PATH still resolves into the formula's cellar, so a
// binary the user replaced since is never removed.
func brewOwns(opts Options, b globalrecord.EngramBinary) (string, error) {
	brew, err := opts.Engram.LookPath("brew")
	if err != nil {
		return "", fmt.Errorf("brew is not on PATH")
	}
	res, err := opts.Engram.Run(context.Background(), []string{brew, "--cellar", b.Formula}, modeTimeout)
	if err != nil {
		return "", err
	}
	cellar := strings.TrimSpace(string(res.Stdout))
	if real, err := filepath.EvalSymlinks(cellar); err == nil {
		cellar = real
	}
	onPath, err := opts.Engram.LookPath("engram")
	if err != nil {
		return "", fmt.Errorf("engram is no longer on PATH")
	}
	resolved, err := filepath.EvalSymlinks(onPath)
	if err != nil || cellar == "" || !strings.HasPrefix(resolved, cellar+string(filepath.Separator)) {
		return "", fmt.Errorf("engram on PATH (%s) no longer comes from brew formula %s", onPath, b.Formula)
	}
	return brew, nil
}

func deleteDownload(b globalrecord.EngramBinary) error {
	resolved, err := ownedDownload(b)
	if err != nil {
		return err
	}
	return os.Remove(resolved)
}

// ownedDownload returns the symlink-resolved file while its hash still matches the one recorded.
func ownedDownload(b globalrecord.EngramBinary) (string, error) {
	resolved, err := filepath.EvalSymlinks(b.Path)
	if err != nil {
		return "", fmt.Errorf("%s is gone", b.Path)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != b.Hash {
		return "", fmt.Errorf("%s changed since Bushi installed it", b.Path)
	}
	return resolved, nil
}
