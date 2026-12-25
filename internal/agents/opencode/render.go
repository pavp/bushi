package opencode

import (
	_ "embed"
	"encoding/json"
	"path/filepath"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

//go:embed plugin/index.js
var plugin string

// pluginSettings is what the plugin reads from the settings.json beside it.
type pluginSettings struct {
	Bin       string      `json:"bin"`
	ConfigDir string      `json:"configDir"`
	Docs      *docsServer `json:"docs,omitempty"`
}

type docsServer struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// onOpenCode closes the instructions with what the shared text does not say of OpenCode: how its subagents work, and
// the checks that have no hook there.
const onOpenCode = `
## On OpenCode

Subagents always run in the background: the call returns at once, and the report comes later as a message. To answer one, correct it or grant it a path, call subagent again with its sessionID.

These Bushi checks do not run on OpenCode yet, so do their part yourself:

- Verification record: a ` + "`" + `bushi-verifier` + "`" + `'s verdict is not recorded, so Bushi's notice after a commit can name work already checked: launch it when the rules above call for it and report its verdict to the user.
- Isolated runs: ` + "`" + `OPENCODE_CONFIG_DIR` + "`" + ` is the variable that redirects OpenCode's configuration.
`

// Render describes whole files only; OpenCode's own config file is never edited.
func (a Adapter) Render(state content.DesiredState, bushiPath string) ([]plan.Desired, error) {
	settings := pluginSettings{Bin: bushiPath, ConfigDir: a.Dir}
	if docs := state.DocsLookup; docs != nil {
		settings.Docs = &docsServer{Name: docs.Name, URL: docs.URL}
	}
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	// The plugin comes after the files it reads: a running OpenCode loads it as soon as it appears.
	dir := a.pluginDir()
	out := []plan.Desired{
		file("instructions", filepath.Join(dir, "instructions.md"), state.OutputStyle+onOpenCode),
		file("plugin.settings", filepath.Join(dir, "settings.json"), string(settingsJSON)+"\n"),
		file("plugin", filepath.Join(dir, "index.js"), plugin),
	}
	for _, agent := range state.Agents {
		out = append(out, file("agent."+agent.Name, filepath.Join(a.Dir, "agents", agent.Name+".md"), agentFile(agent)))
	}
	for _, s := range state.Skills {
		for _, f := range s.Files {
			out = append(out, file("skill."+s.Name+"/"+f.Path, filepath.Join(a.Dir, "skills", s.Name, filepath.FromSlash(f.Path)), f.Content))
		}
	}
	return out, nil
}

func file(id, path, content string) plan.Desired {
	return plan.Desired{
		Entry:   manifest.Entry{ID: id, Kind: manifest.KindFile, File: path, Hash: manifest.HashBytes([]byte(content))},
		Content: []byte(content),
	}
}
