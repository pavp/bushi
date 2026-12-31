package content

// PluginSettingsID is the file that carries the built-in agent's override on a runtime where Bushi is a plugin.
const PluginSettingsID = "plugin.settings"

// DesiredState is everything Bushi installs, runtime-neutral; an adapter only gives it a format and a location.
type DesiredState struct {
	Thresholds  Thresholds
	OutputStyle string
	Agents      []Agent
	Skills      []Skill
	Deny        Deny
	DocsLookup  *DocsLookup
	// Memory is the Engram capability; it is off only when the user opts out.
	Memory bool
	// BuiltinModel and BuiltinEffort are the override of the runtime's built-in general agent; empty inherits. The
	// digest is of the state without overrides, so it leaves them out.
	BuiltinModel  string `json:",omitempty"`
	BuiltinEffort string `json:",omitempty"`
}

func Desired(th Thresholds, f Features) (DesiredState, error) {
	style, err := OutputStyle(th, f)
	if err != nil {
		return DesiredState{}, err
	}
	agents, err := Agents(th, f)
	if err != nil {
		return DesiredState{}, err
	}
	skills, err := skills(th, f.Vocabulary)
	if err != nil {
		return DesiredState{}, err
	}
	state := DesiredState{Thresholds: th, OutputStyle: style, Agents: agents, Skills: skills, Deny: BaseDeny(), Memory: !f.NoMemory}
	if !f.NoDocsLookup {
		docs := context7
		state.DocsLookup = &docs
	}
	return state, nil
}
