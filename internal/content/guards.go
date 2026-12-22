package content

// Deny is blocked outright: exact destructive commands and secret paths. It is seeded only into a
// configuration with no deny list. Paths without "~/" are relative to the working directory on purpose:
// they protect the project's own secrets, and also block templates such as .env.example.
type Deny struct {
	Commands []string
	Paths    []string
}

// Rules writes the seeds in Claude Code's permission rule syntax.
func (d Deny) Rules() []string {
	var rules []string
	for _, c := range d.Commands {
		rules = append(rules, "Bash("+c+")")
	}
	for _, p := range d.Paths {
		rules = append(rules, "Read("+p+")", "Edit("+p+")")
	}
	return rules
}

// BaseDeny returns the deny seeds ported from the base list.
func BaseDeny() Deny {
	return Deny{
		Commands: []string{"rm -rf /", "sudo rm -rf /", "rm -rf ~", "sudo rm -rf ~"},
		Paths: []string{".env", ".env.*", "~/.ssh/**", "~/.credentials/**", "~/Library/Keychains/**",
			"~/.aws/credentials", "~/.config/gh/hosts.yml", "**/*.pem", "**/*.key", "**/secrets/*"},
	}
}
