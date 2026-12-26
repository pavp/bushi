package install

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
)

// setupSnapshot is what existed before engram setup ran, so Bushi claims only what setup added.
type setupSnapshot struct {
	present map[string]bool
	allow   map[string]bool
	docs    map[string][]byte
}

func snapshotSetup(a Adapter) setupSnapshot {
	s := setupSnapshot{present: map[string]bool{}, allow: map[string]bool{}, docs: map[string][]byte{}}
	mcp, _ := a.EngramMCP()
	for _, e := range append(a.EngramSetupKeys(), mcp) {
		obs, _ := observe(e)
		s.present[e.ID] = obs.Present
		if _, ok := s.docs[e.File]; !ok {
			s.docs[e.File], _ = readOptional(e.File)
		}
	}
	file, path, prefixes := a.EngramAllowRules()
	for _, r := range allowRules(file, path, prefixes) {
		s.allow[r] = true
	}
	if _, ok := s.docs[file]; !ok {
		s.docs[file], _ = readOptional(file)
	}
	return s
}

func allowRules(file string, path, prefixes []string) []string {
	data, err := readOptional(file)
	if err != nil || data == nil {
		return nil
	}
	raw, ok, err := jsonedit.Get(data, path)
	if err != nil || !ok {
		return nil
	}
	var items []any
	json.Unmarshal(raw, &items)
	var out []string
	for _, it := range items {
		if s, ok := it.(string); ok && slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(s, p) }) {
			out = append(out, s)
		}
	}
	return out
}

// missingParents counts the containers on path, from the innermost, that did not exist in doc.
func missingParents(doc []byte, path []string) int {
	n := 0
	for k := len(path); k > 0; k-- {
		if _, ok, _ := jsonedit.Get(doc, path[:k]); ok {
			break
		}
		n++
	}
	return n
}

func claimSetupKeys(a Adapter, before setupSnapshot, m *manifest.Manifest) {
	claimed := func(id string) bool {
		return slices.ContainsFunc(m.Engram.Keys, func(e manifest.Entry) bool { return e.ID == id })
	}
	for _, e := range a.EngramSetupKeys() {
		obs, err := observe(e)
		if err != nil || !obs.Present || before.present[e.ID] || claimed(e.ID) {
			continue
		}
		e.Hash, e.NewContainers = obs.Hash, missingParents(before.docs[e.File], e.JSONPath[:len(e.JSONPath)-1])
		m.Engram.Keys = append(m.Engram.Keys, e)
	}
	file, path, prefixes := a.EngramAllowRules()
	for _, r := range allowRules(file, path, prefixes) {
		id := "engram.settings.permissions.allow." + r
		if before.allow[r] || claimed(id) {
			continue
		}
		raw, _ := json.Marshal(r)
		hash, _ := manifest.HashJSON(raw)
		m.Engram.Keys = append(m.Engram.Keys, manifest.Entry{ID: id, Kind: manifest.KindJSONElement, File: file, JSONPath: path, Match: r,
			Hash: hash, NewContainers: missingParents(before.docs[file], path)})
	}
	mcp, _ := a.EngramMCP()
	if obs, err := observe(mcp); err == nil && obs.Present && !before.present[mcp.ID] && m.Engram.MCP == nil {
		mcp.Hash, mcp.NewContainers = obs.Hash, missingParents(before.docs[mcp.File], mcp.JSONPath[:len(mcp.JSONPath)-1])
		m.Engram.MCP = &mcp
	}
}

// keyAction re-reads the disk so a key the user changed since setup is kept and reported, never removed.
func keyAction(e manifest.Entry) string {
	obs, err := observe(e)
	switch {
	case err != nil:
		return "keep"
	case e.Kind == manifest.KindJSONElement:
		data, _ := readOptional(e.File)
		if _, _, found, _ := findElement(data, e.JSONPath, e.Match); !found {
			return "gone"
		}
		return "remove"
	case !obs.Present:
		return "gone"
	case obs.Hash != e.Hash:
		return "keep"
	}
	return "remove"
}

// planSetupKeys names what happens to each key; with leaving, Bushi's own directory goes whole, changed files included.
func planSetupKeys(opts Options, m *manifest.Manifest, leaving bool) {
	if opts.Engram.Run == nil || m.Engram == nil {
		return
	}
	for _, e := range m.Engram.Keys {
		action, file := keyAction(e), e.File
		if leaving && action == "keep" && filepath.Dir(file) == filepath.Dir(manifest.Path(opts.Adapter.ConfigDir())) {
			action, file = "remove", file+" (changed by hand)"
		}
		fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", action, e.ID, file)
	}
	if m.Engram.MCP != nil {
		fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", keyAction(*m.Engram.MCP), m.Engram.MCP.ID, m.Engram.MCP.File)
	}
}

// removeSetupKeys keeps the plugin's enabledPlugins entry when pluginOK is false: the plugin is still installed.
func removeSetupKeys(opts Options, m *manifest.Manifest, pluginOK bool) {
	if opts.Engram.Run == nil || m.Engram == nil {
		return
	}
	var changes []jsonChange
	for _, e := range m.Engram.Keys {
		action := keyAction(e)
		if action == "keep" || !pluginOK && e.ID == opts.Adapter.EngramPluginSetting() {
			continue
		}
		if e.Kind == manifest.KindFile {
			if err := removeOwnedFile(e); err != nil {
				fmt.Fprintf(opts.Out, "warning: could not remove %s (%v); remove it by hand\n", e.File, err)
			}
			continue
		}
		// A key Claude already removed (the plugin uninstall drops enabledPlugins) still leaves its container to prune.
		if e.Kind == manifest.KindJSONElement {
			if action == "remove" {
				changes = append(changes, elementChange(e, nil))
			}
			changes = append(changes, pruneChanges(e, e.JSONPath)...)
		} else {
			if action == "remove" {
				changes = append(changes, deleteChange(e))
			}
			changes = append(changes, pruneChanges(e, e.JSONPath[:len(e.JSONPath)-1])...)
		}
	}
	if err := applyJSON(changes); err != nil {
		fmt.Fprintf(opts.Out, "warning: could not remove the settings engram setup added (%v); remove them by hand\n", err)
	}
	if m.Engram.MCP == nil || keyAction(*m.Engram.MCP) != "remove" {
		return
	}
	_, argv := opts.Adapter.EngramMCP()
	if _, err := opts.Engram.Run(context.Background(), argv, pluginUninstallTimeout); err != nil {
		fmt.Fprintf(opts.Out, "warning: could not remove the engram MCP server (%v); run: CLAUDE_CONFIG_DIR=%s %s\n", err, opts.Adapter.ConfigDir(), strings.Join(argv, " "))
		return
	}
	mcp := *m.Engram.MCP
	if err := applyJSON(pruneChanges(mcp, mcp.JSONPath[:len(mcp.JSONPath)-1])); err != nil {
		fmt.Fprintf(opts.Out, "warning: could not prune %s (%v)\n", mcp.File, err)
	}
}
