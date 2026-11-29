package claude

import (
	"strings"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
)

// overrideFindings reports the agent model overrides and the settings env variables that defeat them.
// Only settings env is read: the shell environment of a later session is unknown here.
func overrideFindings(dir string, layers []settingsFile) []check.Finding {
	cfg, err := config.Load(dir)
	if err != nil {
		return []check.Finding{{ID: "model-override", Level: check.Warn, Consumers: []check.Consumer{check.Doctor}, Message: "not checked: the agent overrides in the Bushi config are unknown", Remedy: "fix the config first"}}
	}
	if len(cfg.Agents) == 0 {
		return nil
	}
	var active []string
	pinsModel, pinsEffort := false, false
	for _, name := range content.AgentNames() {
		if o, ok := cfg.Agents[name]; ok {
			active = append(active, name+": "+o.Describe())
			pinsModel = pinsModel || o.Model != ""
			pinsEffort = pinsEffort || o.Effort != ""
		}
	}
	f := check.Finding{ID: "model-override", Level: check.OK, Consumers: []check.Consumer{check.Doctor}, Message: "agent overrides: " + strings.Join(active, "; ")}
	var defeated, remedies []string
	if v, from := effective(layers, "env", "CLAUDE_CODE_SUBAGENT_MODEL_FORCE"); pinsModel && from != nil && (v == "1" || v == "true") {
		defeated = append(defeated, "CLAUDE_CODE_SUBAGENT_MODEL_FORCE in "+from.path+" makes Claude Code ignore the agents' model")
		remedies = append(remedies, "remove CLAUDE_CODE_SUBAGENT_MODEL_FORCE from "+from.path)
	}
	if v, from := effective(layers, "env", "CLAUDE_CODE_EFFORT_LEVEL"); pinsEffort && from != nil && v != "" {
		defeated = append(defeated, "CLAUDE_CODE_EFFORT_LEVEL in "+from.path+" takes precedence over the agents' effort")
		remedies = append(remedies, "remove CLAUDE_CODE_EFFORT_LEVEL from "+from.path)
	}
	if len(defeated) > 0 {
		f.Level, f.Consumers = check.Warn, []check.Consumer{check.Doctor, check.Install}
		f.Message += "; " + strings.Join(defeated, "; ")
		f.Remedy = strings.Join(remedies, "; ") + ", or bushi config reset the agent"
	}
	return []check.Finding{f}
}
