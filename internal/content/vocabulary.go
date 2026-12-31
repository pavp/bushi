package content

// Vocabulary names the runtime's tools and product wherever instructions mention them; the zero value
// names Claude Code's, so a caller that sets nothing renders the Claude Code wording.
type Vocabulary struct {
	// Product is the runtime's name.
	Product string
	// Agent, Skill, Shell and Ask are the tools that delegate, load a skill, run a command and ask the user.
	Agent, Skill, Shell, Ask string
	// FileEdit lists the tools that write files, as one comma-separated phrase.
	FileEdit string
	// GeneralAgent is the built-in subagent that takes reviews, consultations and blind walks.
	GeneralAgent string
}

var claudeCode = Vocabulary{
	Product:      "Claude Code",
	Agent:        "Agent",
	Skill:        "Skill",
	Shell:        "Bash",
	Ask:          "AskUserQuestion",
	FileEdit:     "Edit, Write",
	GeneralAgent: "general-purpose",
}

// BuiltinAgent is GeneralAgent with the zero value resolved, for whoever handles its override.
func (v Vocabulary) BuiltinAgent() string { return v.resolved().GeneralAgent }

func (v Vocabulary) resolved() Vocabulary {
	if v == (Vocabulary{}) {
		return claudeCode
	}
	return v
}
