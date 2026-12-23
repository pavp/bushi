package content

// Vocabulary names the runtime's tools and product wherever instructions mention them; the zero value
// names Claude Code's, so a caller that sets nothing renders the Claude Code wording.
type Vocabulary struct {
	// Product is the runtime's name.
	Product string
	// Agent, Skill, Shell and Ask are the tools that delegate, load a skill, run a command and ask the user.
	Agent, Skill, Shell, Ask string
	// SkillFile reports that Skill reads a skill's file, which an agent can do too.
	SkillFile bool
	// FileEdit lists the tools that write files, as one comma-separated phrase.
	FileEdit string
	// GeneralAgent is the built-in subagent that takes reviews, consultations and blind walks.
	GeneralAgent string
	// Style is what the runtime calls the instructions Bushi installs.
	Style string
}

var claudeCode = Vocabulary{
	Product:      "Claude Code",
	Agent:        "Agent",
	Skill:        "Skill",
	Shell:        "Bash",
	Ask:          "AskUserQuestion",
	FileEdit:     "Edit, Write",
	GeneralAgent: "general-purpose",
	Style:        "output style",
}

// Resolved fills the zero value with Claude Code's names.
func (v Vocabulary) Resolved() Vocabulary {
	if v == (Vocabulary{}) {
		return claudeCode
	}
	return v
}
