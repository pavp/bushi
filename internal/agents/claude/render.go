package claude

import (
	"encoding/json"
	"path/filepath"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

const styleName = "Bushi"

// Render is pure: owned files come first, so settings.json never points at a file not yet on disk.
func Render(root Root, bushiPath string, th content.Thresholds) ([]plan.Desired, error) {
	settings := filepath.Join(root.Dir, "settings.json")
	command := bushiPath + " hook session-start"
	hookEntry, err := json.Marshal(map[string]any{
		"hooks": []map[string]string{{"type": "command", "command": command}},
	})
	if err != nil {
		return nil, err
	}
	styleValue, _ := json.Marshal(styleName)
	body, err := content.OutputStyle(th)
	if err != nil {
		return nil, err
	}
	outputStyle := "---\nname: " + styleName + "\ndescription: " + content.StyleDescription + "\n---\n\n" + body

	agents, err := content.Agents(th)
	if err != nil {
		return nil, err
	}
	out := []plan.Desired{file("output-style", filepath.Join(root.Dir, "output-styles", "bushi.md"), outputStyle)}
	for _, a := range agents {
		out = append(out, file("agent."+a.Name, filepath.Join(root.Dir, "agents", a.Name+".md"), agentFile(a)))
	}
	style, err := jsonEntry("settings.outputStyle", manifest.KindJSON, settings, []string{"outputStyle"}, "", styleValue)
	if err != nil {
		return nil, err
	}
	style.OnForeign = plan.OverwritePrevious
	attribution, err := jsonEntry("settings.attribution", manifest.KindJSON, settings, []string{"attribution"}, "", []byte("false"))
	if err != nil {
		return nil, err
	}
	hook, err := jsonEntry("settings.hooks.SessionStart", manifest.KindJSONElement, settings, []string{"hooks", "SessionStart"}, command, hookEntry)
	if err != nil {
		return nil, err
	}
	return append(out, style, attribution, hook), nil
}

func agentFile(a content.Agent) string {
	tools := "tools: Read, Glob, Grep, Bash"
	if a.Access == content.AccessWrite {
		tools = "disallowedTools: Agent"
	}
	return "---\nname: " + a.Name + "\ndescription: " + a.Description + "\n" + tools + "\n---\n\n" + a.Body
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
