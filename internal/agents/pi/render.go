package pi

import (
	_ "embed"
	"encoding/json"
	"path/filepath"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

//go:embed package/index.ts
var extension string

//go:embed package/jobs.ts
var extensionJobs string

// relaySettings is the package file that tells the extension which bushi answers its events.
const relaySettings = "bushi.json"

// Render lays Bushi out as a local Pi package under the agent directory, files first, so settings.json
// never names a package that is not yet on disk.
func (a Adapter) Render(state content.DesiredState, bushiPath string) ([]plan.Desired, error) {
	pkg := a.packageDir()
	manifestJSON, err := json.MarshalIndent(map[string]any{
		"name":     "bushi",
		"private":  true,
		"keywords": []string{"pi-package"},
		"pi":       map[string]any{"extensions": []string{"./index.ts"}, "skills": []string{"./skills"}},
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	relayJSON, err := json.Marshal(map[string]string{"bin": bushiPath})
	if err != nil {
		return nil, err
	}
	agents, err := agentDefinitions(state.Agents)
	if err != nil {
		return nil, err
	}
	out := []plan.Desired{
		file("package.json", filepath.Join(pkg, "package.json"), string(manifestJSON)+"\n"),
		file("instructions", filepath.Join(pkg, "instructions.md"), state.OutputStyle),
		file("agents", filepath.Join(pkg, "agents.json"), agents),
		file("extension.settings", filepath.Join(pkg, relaySettings), string(relayJSON)+"\n"),
		file("extension.jobs", filepath.Join(pkg, "jobs.ts"), extensionJobs),
		file("extension", filepath.Join(pkg, "index.ts"), extension),
	}
	for _, s := range state.Skills {
		for _, f := range s.Files {
			out = append(out, file("skill."+s.Name+"/"+f.Path, filepath.Join(pkg, "skills", s.Name, filepath.FromSlash(f.Path)), f.Content))
		}
	}
	permissions, err := a.permissionsSeed(state.Deny)
	if err != nil {
		return nil, err
	}
	out = append(out, permissions)
	if a.limitsWeb() {
		out = append(out, a.webSettingsSeed())
	}
	entry, err := jsonElement("settings.packages.bushi", filepath.Join(a.Dir, "settings.json"), []string{"packages"}, PackageSource)
	if err != nil {
		return nil, err
	}
	out = append(out, entry)
	if docs := state.DocsLookup; docs != nil {
		// Pi's default exposure hides a server's tools behind codemode, where the instructions' lookups would not find them.
		server, err := json.Marshal(map[string]string{"url": docs.URL, "exposure": "direct"})
		if err != nil {
			return nil, err
		}
		hash, err := manifest.HashJSON(server)
		if err != nil {
			return nil, err
		}
		out = append(out, plan.Desired{
			Entry:   manifest.Entry{ID: "mcp.mcpServers." + docs.Name, Kind: manifest.KindJSON, File: filepath.Join(a.Dir, "mcp.json"), JSONPath: []string{"mcpServers", docs.Name}, Hash: hash},
			Content: server,
		})
	}
	return out, nil
}

// agentTools are Pi's tools for each role. No agent has the ones that launch agents, use the web or run a command in
// the background.
var agentTools = map[content.Access][]string{
	content.AccessRead:  {"read", "grep", "find", "ls", "bash"},
	content.AccessWrite: {"read", "grep", "find", "ls", "bash", "edit", "write"},
}

type agentDefinition struct {
	Description string   `json:"description"`
	Tools       []string `json:"tools"`
	// Skills is whether the agent is told of the user's skills: only the writer is given skills to load.
	Skills   bool   `json:"skills"`
	MaxTurns int    `json:"maxTurns,omitempty"`
	Prompt   string `json:"prompt"`
}

// agentDefinitions is the package file the extension opens agents from, by name.
func agentDefinitions(agents []content.Agent) (string, error) {
	definitions := map[string]agentDefinition{}
	for _, a := range agents {
		definitions[a.Name] = agentDefinition{Description: a.Description, Tools: agentTools[a.Access], Skills: a.Access == content.AccessWrite, MaxTurns: a.MaxTurns, Prompt: a.Body}
	}
	out, err := json.MarshalIndent(definitions, "", "  ")
	return string(out) + "\n", err
}

func file(id, path, content string) plan.Desired {
	return plan.Desired{
		Entry:   manifest.Entry{ID: id, Kind: manifest.KindFile, File: path, Hash: manifest.HashBytes([]byte(content))},
		Content: []byte(content),
	}
}

// jsonElement is a string element of a settings array, found again by its own value.
func jsonElement(id, path string, jsonPath []string, value string) (plan.Desired, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return plan.Desired{}, err
	}
	hash, err := manifest.HashJSON(raw)
	if err != nil {
		return plan.Desired{}, err
	}
	return plan.Desired{
		Entry:   manifest.Entry{ID: id, Kind: manifest.KindJSONElement, File: path, JSONPath: jsonPath, Match: value, Hash: hash},
		Content: raw,
	}, nil
}
