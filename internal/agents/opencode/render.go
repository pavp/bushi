package opencode

import (
	"path/filepath"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

// missingChecks closes the instructions: the shared text counts on checks that have no hook on OpenCode.
const missingChecks = `
## On OpenCode

These Bushi checks do not run on OpenCode yet, so do their part yourself:

- Task document format: run ` + "`" + `bushi task check` + "`" + ` after every write to a task document, and fix what it reports before anything else.
- Plan approval: nothing holds the work back, so when a plan waits for approval, wait for the user's typed approval yourself before the first source write or writer launch.
- Context zones: no context zone notices arrive, so update the task document at each unit boundary and read every rule for zone high as not reached.
- Verification record: a ` + "`" + `bushi-verifier` + "`" + `'s verdict is not recorded and no hook asks for one, so launch it when the rules above call for it and report its verdict to the user.
- Isolated runs: ` + "`" + `OPENCODE_CONFIG_DIR` + "`" + ` is the variable that redirects OpenCode's configuration.
`

// Render describes whole files only; OpenCode's own config file is never edited.
func (a Adapter) Render(state content.DesiredState, _ string) ([]plan.Desired, error) {
	out := []plan.Desired{file("instructions", filepath.Join(a.Dir, "bushi", "instructions.md"), state.OutputStyle+missingChecks)}
	for _, agent := range state.Agents {
		out = append(out, file("agent."+agent.Name, filepath.Join(a.Dir, "agents", agent.Name+".md"), agentFile(agent)))
	}
	for _, s := range state.Skills {
		for _, f := range s.Files {
			out = append(out, file("skill."+s.Name+"/"+f.Path, filepath.Join(a.Dir, "skills", s.Name, filepath.FromSlash(f.Path)), f.Content))
		}
	}
	return out, nil
}

func file(id, path, content string) plan.Desired {
	return plan.Desired{
		Entry:   manifest.Entry{ID: id, Kind: manifest.KindFile, File: path, Hash: manifest.HashBytes([]byte(content))},
		Content: []byte(content),
	}
}
