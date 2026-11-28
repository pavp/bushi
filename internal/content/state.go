package content

// DesiredState is everything Bushi installs, runtime-neutral; an adapter only gives it a format and a location.
type DesiredState struct {
	Thresholds  Thresholds
	OutputStyle string
	Agents      []Agent
	Skills      []Skill
	Guards      []Guard
}

func Desired(th Thresholds) (DesiredState, error) {
	style, err := OutputStyle(th)
	if err != nil {
		return DesiredState{}, err
	}
	agents, err := Agents(th)
	if err != nil {
		return DesiredState{}, err
	}
	skills, err := Skills(th)
	if err != nil {
		return DesiredState{}, err
	}
	return DesiredState{Thresholds: th, OutputStyle: style, Agents: agents, Skills: skills, Guards: Guards()}, nil
}
