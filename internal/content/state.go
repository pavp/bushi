package content

// DesiredState is everything Bushi installs, runtime-neutral; an adapter only gives it a format and a location.
type DesiredState struct {
	Thresholds  Thresholds
	OutputStyle string
	Agents      []Agent
	Skills      []Skill
	Guards      []Guard
	Deny        Deny
	DocsLookup  *DocsLookup
	// Memory is the Engram capability; it is off only when the user opts out.
	Memory bool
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
	skills, err := Skills(th)
	if err != nil {
		return DesiredState{}, err
	}
	state := DesiredState{Thresholds: th, OutputStyle: style, Agents: agents, Skills: skills, Guards: Guards(), Deny: BaseDeny(), Memory: !f.NoMemory}
	if !f.NoDocsLookup {
		docs := context7
		state.DocsLookup = &docs
	}
	return state, nil
}
