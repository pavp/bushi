package opencode

import (
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/content"
)

// deniedActions are OpenCode's permission actions each role loses. OpenCode asks for edit when a tool edits,
// writes or patches a file. None asks the user, since its report is its only answer, and only the reviewer launches others.
var deniedActions = map[content.Access][]string{
	content.AccessRead:  {"edit", "subagent", "question"},
	content.AccessWrite: {"subagent", "question"},
	// The plugin takes away the rest of the reviewer's tools. Neither "*" nor an allow may stand here: an agent's rules
	// win over the user's, so they would undo the commands and directories the user denied or wants to be asked about.
	content.AccessReview:     {"edit", "subagent", "question", "skill", "execute", "webfetch", "websearch"},
	content.AccessCoordinate: {"edit", "question", "skill", "execute", "webfetch", "websearch", "subagent"},
}

// agentFile is an agent in OpenCode's own format; its permissions key is what makes OpenCode read it as v2.
func agentFile(a content.Agent) string {
	var b strings.Builder
	b.WriteString("---\ndescription: " + a.Description + "\nmode: subagent\n")
	if a.MaxTurns > 0 {
		b.WriteString("steps: " + strconv.Itoa(a.MaxTurns) + "\n")
	}
	if a.Model != "" {
		b.WriteString("model: " + a.Model)
		if a.Effort != "" {
			b.WriteString("#" + a.Effort)
		}
		b.WriteString("\n")
	}
	b.WriteString("permissions:\n")
	for _, action := range deniedActions[a.Access] {
		b.WriteString("  - { action: " + action + `, resource: "*", effect: deny }` + "\n")
	}
	// The one allow an agent holds, after the deny it narrows: OpenCode has no way to deny every agent but one.
	if a.Access == content.AccessCoordinate {
		b.WriteString(`  - { action: subagent, resource: "bushi-review-lens", effect: allow }` + "\n")
	}
	b.WriteString("---\n\n" + a.Body)
	return b.String()
}
