package pi

import "github.com/pavp/bushi/internal/agents"

// CheckLaunch refuses a launch that does not say which agent works on what, which no other check would see;
// refused reports whether it did.
func CheckLaunch(e agents.Event) (d agents.Decision, refused bool) {
	if e.Tool.AgentID == "" || e.Tool.SubagentType != "" && e.Tool.Prompt != "" {
		return agents.Decision{}, false
	}
	return refuse(e, "agent-launch", "it needs an agent and task, both as text"), true
}
