package content

import "slices"

// GuardCategory names why a command must prompt before it runs.
type GuardCategory string

const (
	GuardPublish        GuardCategory = "publish"
	GuardDestructiveGit GuardCategory = "destructive-git"
	GuardRemote         GuardCategory = "remote"
)

// Guard is a command prefix that must prompt before it runs, in any permission mode. A "*" inside Command
// stands for one argument; each adapter adds its own match-the-rest syntax. Guards catch accidents, not
// attacks: wrapped forms such as sh -c or an absolute binary path are not matched.
type Guard struct {
	Category GuardCategory
	Command  string
}

var guards = []Guard{
	{GuardPublish, "git push"}, {GuardPublish, "git -C * push"},
	{GuardDestructiveGit, "git reset --hard"}, {GuardDestructiveGit, "git -C * reset --hard"},
	{GuardDestructiveGit, "git clean"}, {GuardDestructiveGit, "git -C * clean"},
	{GuardDestructiveGit, "git branch -D"}, {GuardDestructiveGit, "git -C * branch -D"},
	{GuardDestructiveGit, "git checkout --"}, {GuardDestructiveGit, "git restore"},
	{GuardPublish, "gh pr create"}, {GuardPublish, "gh pr merge"},
	{GuardRemote, "ssh"}, {GuardRemote, "scp"}, {GuardRemote, "sftp"}, {GuardRemote, "rsync"},
}

// Guards returns the commands Bushi guards, in install order.
func Guards() []Guard { return slices.Clone(guards) }

// Deny is blocked outright, never asked: exact destructive commands and secret paths. It is seeded only
// into a configuration with no deny list. Paths without "~/" are relative to the working directory on
// purpose: they protect the project's own secrets, and also block templates such as .env.example.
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
