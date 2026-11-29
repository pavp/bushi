package content

// Deny is blocked outright: exact destructive commands and secret paths. It is seeded only into a
// configuration with no deny list. Paths without "~/" are relative to the working directory on purpose:
// they protect the project's own secrets, and also block templates such as .env.example.
type Deny struct {
	Commands []string
	Paths    []string
}

// BaseDeny returns the deny seeds ported from the base list.
func BaseDeny() Deny {
	return Deny{
		Commands: []string{"rm -rf /", "sudo rm -rf /", "rm -rf ~", "sudo rm -rf ~"},
		Paths: []string{".env", ".env.*", "~/.ssh/**", "~/.credentials/**", "~/Library/Keychains/**",
			"~/.aws/credentials", "~/.config/gh/hosts.yml", "**/*.pem", "**/*.key", "**/secrets/*"},
	}
}
