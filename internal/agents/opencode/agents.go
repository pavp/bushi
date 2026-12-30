package opencode

import (
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/content"
)

// deniedActions are OpenCode's permission actions each role loses. OpenCode asks for edit when a tool edits,
// writes or patches a file. No agent launches others or asks the user, since its report is its only answer.
var deniedActions = map[content.Access][]string{
	content.AccessRead:  {"edit", "subagent", "question"},
	content.AccessWrite: {"subagent", "question"},
}

// reviewPermissions leaves only the tools that read, since every other tool's definition would weigh on each lens.
// Allowing read again would drop OpenCode's own question before an environment file, so it is restated.
var reviewPermissions = []struct{ action, resource, effect string }{
	{`"*"`, "*", "deny"},
	{"read", "*", "allow"},
	{"read", "*.env", "ask"},
	{"read", "*.env.*", "ask"},
	{"read", "*.env.example", "allow"},
	{"glob", "*", "allow"},
	{"grep", "*", "allow"},
	{"shell", "*", "allow"},
	{"external_directory", "*", "allow"},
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
	if a.Access == content.AccessReview {
		for _, p := range reviewPermissions {
			b.WriteString("  - { action: " + p.action + `, resource: "` + p.resource + `", effect: ` + p.effect + " }\n")
		}
	}
	b.WriteString("---\n\n" + a.Body)
	return b.String()
}
