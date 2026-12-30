package content

// Access is an agent's abstract capability; each adapter maps it to its own tool names.
type Access string

const (
	// AccessWrite edits and runs commands but never delegates.
	AccessWrite Access = "write"
	// AccessRead reads and runs commands without file-editing tools.
	AccessRead Access = "read"
	// AccessReview is AccessRead without the project's instructions or any tool beyond reading, searching and the shell.
	AccessReview Access = "review"
	// AccessCoordinate is AccessReview plus launching the agents of the review it leads.
	AccessCoordinate Access = "coordinate"
)

type Agent struct {
	Name        string
	Description string
	Access      Access
	Body        string
	// Model and Effort stay out of the digest when unset, so installs without an override keep theirs.
	Model  string `json:",omitempty"`
	Effort string `json:",omitempty"`
	// MaxTurns stays out of the digest when unset, so agents without a turn cap keep theirs.
	MaxTurns int `json:",omitempty"`
}

// reviewLens has no model of its own to set: it runs with its coordinator's.
const reviewLens = "bushi-review-lens"

var agentSpecs = []struct {
	name, description, template string
	access                      Access
}{
	{"bushi-writer", "Bounded implementation worker that edits only its declared surfaces and reports observed checks.", "writer.md.tmpl", AccessWrite},
	{"bushi-explorer", "Read-only explorer that maps code and returns path:line evidence; never for reviews.", "explorer.md.tmpl", AccessRead},
	{"bushi-verifier", "Independent read-only verifier that gives one verdict per spec item with reproduced evidence.", "verifier.md.tmpl", AccessRead},
	{"bushi-reviewer", "Coordinator of a whole review, read-only; launched only by the bushi-review skill.", "reviewer.md.tmpl", AccessCoordinate},
	{reviewLens, "Read-only reviewer for one lens of a review; launched only by bushi-reviewer.", "review-lens.md.tmpl", AccessReview},
}

// AgentRole returns an agent's one-line description, empty for a name Bushi does not ship.
func AgentRole(name string) string {
	for _, s := range agentSpecs {
		if s.name == name {
			return s.description
		}
	}
	return ""
}

// Agents returns Bushi's agent definitions in install order.
func Agents(th Thresholds, f Features) ([]Agent, error) {
	out := make([]Agent, 0, len(agentSpecs))
	for _, s := range agentSpecs {
		body, err := renderFS(templates, s.template, th, f)
		if err != nil {
			return nil, err
		}
		a := Agent{Name: s.name, Description: s.description, Access: s.access, Body: body}
		if s.name == "bushi-explorer" {
			a.MaxTurns = th.ExplorerMaxTurns
		}
		out = append(out, a)
	}
	return out, nil
}
