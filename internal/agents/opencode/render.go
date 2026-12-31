package opencode

import (
	_ "embed"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

//go:embed plugin/tui.js
var tuiPlugin string

//go:embed plugin/index.js
var plugin string

// pluginSettings is what the plugin reads from the settings.json beside it.
type pluginSettings struct {
	Bin       string      `json:"bin"`
	ConfigDir string      `json:"configDir"`
	Docs      *docsServer `json:"docs,omitempty"`
	Engram    bool        `json:"engram,omitempty"`
	// General is the model of OpenCode's built-in general agent, which has no agent file of Bushi's.
	General *modelRef `json:"general,omitempty"`
}

// modelRef is a model as OpenCode's plugin API names it.
type modelRef struct {
	ProviderID string `json:"providerID"`
	ID         string `json:"id"`
	Variant    string `json:"variant,omitempty"`
}

type docsServer struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// onOpenCode closes the instructions with what the shared text does not say of OpenCode: how its subagents
// work, how to stay reachable while a command runs and how to isolate a run.
const onOpenCode = `
## On OpenCode

Subagents always run in the background: the call returns at once, and the report comes later as a message. To answer one, correct it or grant it a path, call subagent again with its sessionID.

A message the user types while you work reaches you only when the running call ends. Run a command you expect to take over 30 seconds, such as a test suite, a build or a wait for CI or a release, as a shell call of its own with ` + "`background: true` and no `timeout`" + `, which there would stop it. Never put a commit in it: commit first, in the foreground. Then do what does not depend on the result, or end the turn: the result comes as a message, and until it does the check has not passed.

` + "`" + `OPENCODE_CONFIG_DIR` + "`" + ` is the variable that redirects OpenCode's configuration.
`

// readsMark starts the line the installed index.js ends with. OpenCode watches only that file, so a hash of the files
// the plugin reads makes a running OpenCode load it again when only they change.
const readsMark = "// Reads "

// Render describes whole files only; OpenCode's own config file is never edited.
func (a Adapter) Render(state content.DesiredState, bushiPath string) ([]plan.Desired, error) {
	settings := pluginSettings{Bin: bushiPath, ConfigDir: a.Dir, Engram: state.Memory}
	if docs := state.DocsLookup; docs != nil {
		settings.Docs = &docsServer{Name: docs.Name, URL: docs.URL}
	}
	if provider, id, ok := strings.Cut(state.BuiltinModel, "/"); ok {
		settings.General = &modelRef{ProviderID: provider, ID: id, Variant: state.BuiltinEffort}
	}
	settingsJSON, err := json.Marshal(settings)
	if err != nil {
		return nil, err
	}
	instructions := state.OutputStyle + onOpenCode
	reads := readsMark + manifest.HashBytes([]byte(instructions+string(settingsJSON))) + "\n"
	// The plugin comes after the files it reads: a running OpenCode loads it as soon as it appears.
	dir := a.pluginDir()
	out := []plan.Desired{
		file("instructions", filepath.Join(dir, "instructions.md"), instructions),
		file(content.PluginSettingsID, filepath.Join(dir, "settings.json"), string(settingsJSON)+"\n"),
		file("plugin.tui", filepath.Join(dir, "tui.js"), tuiPlugin),
		file("plugin", filepath.Join(dir, "index.js"), plugin+reads),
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
