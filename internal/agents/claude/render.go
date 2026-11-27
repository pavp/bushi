package claude

import (
	"encoding/json"
	"path/filepath"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

const styleName = "Bushi"

const explorerAgent = `---
name: bushi-explorer
description: Read-only explorer that maps code and returns path:line evidence.
tools: Read, Glob, Grep, Bash
---

You explore the repository and never edit files. Return a handoff of about 2K tokens with path:line evidence, separating what you verified from what you assumed.
`

// Render is pure: owned files come first, so settings.json never points at a file not yet on disk.
func Render(root Root, bushiPath string) ([]plan.Desired, error) {
	settings := filepath.Join(root.Dir, "settings.json")
	command := bushiPath + " hook session-start"
	hookEntry, err := json.Marshal(map[string]any{
		"hooks": []map[string]string{{"type": "command", "command": command}},
	})
	if err != nil {
		return nil, err
	}
	styleValue, _ := json.Marshal(styleName)
	body, err := content.OutputStyle()
	if err != nil {
		return nil, err
	}
	outputStyle := "---\nname: " + styleName + "\ndescription: " + content.StyleDescription + "\n---\n\n" + body

	out := []plan.Desired{
		file("output-style", filepath.Join(root.Dir, "output-styles", "bushi.md"), outputStyle),
		file("agent.bushi-explorer", filepath.Join(root.Dir, "agents", "bushi-explorer.md"), explorerAgent),
	}
	style, err := jsonEntry("settings.outputStyle", manifest.KindJSON, settings, []string{"outputStyle"}, "", styleValue)
	if err != nil {
		return nil, err
	}
	style.OnForeign = plan.OverwritePrevious
	hook, err := jsonEntry("settings.hooks.SessionStart", manifest.KindJSONElement, settings, []string{"hooks", "SessionStart"}, command, hookEntry)
	if err != nil {
		return nil, err
	}
	return append(out, style, hook), nil
}

func file(id, path, content string) plan.Desired {
	return plan.Desired{
		Entry:   manifest.Entry{ID: id, Kind: manifest.KindFile, File: path, Hash: manifest.HashBytes([]byte(content))},
		Content: []byte(content),
	}
}

func jsonEntry(id string, kind manifest.Kind, path string, jsonPath []string, match string, value []byte) (plan.Desired, error) {
	hash, err := manifest.HashJSON(value)
	if err != nil {
		return plan.Desired{}, err
	}
	return plan.Desired{
		Entry:   manifest.Entry{ID: id, Kind: kind, File: path, JSONPath: jsonPath, Match: match, Hash: hash},
		Content: value,
	}, nil
}
