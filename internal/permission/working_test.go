package permission

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheWorkingDirectoryFollowsLinks(t *testing.T) {
	d := project(t)
	for want, paths := range map[bool][]string{
		true:  {".", "new/file", "sub/link", d.Cwd, d.Cwd + "/plain.txt", "sub/../plain.txt"},
		false: {"..", "../x", "/etc", "~/x", d.Cwd + "x", "keys", "keys/id", "keys/../x", "dangling", d.Rules},
	} {
		for _, path := range paths {
			if got := InWorkingDir(path, d); got != want {
				t.Errorf("%s: inside %v, want %v", path, got, want)
			}
		}
	}
	d.Cwd = filepath.Join(filepath.Dir(d.Cwd), "linkedwork")
	if !InWorkingDir("plain.txt", d) || InWorkingDir("keys/id", d) {
		t.Error("a session opened through a link does not know its own files")
	}
	if InWorkingDir("a", Dirs{}) {
		t.Error("a file is inside no directory")
	}
}

func TestProtectedPathsAreNeverAllowed(t *testing.T) {
	d := project(t)
	d.Agent = filepath.Join(filepath.Dir(d.Cwd), "agent")
	for link, target := range map[string]string{"hooks": ".git/hooks", "settings": "../agent/new.json"} {
		if err := os.Symlink(target, filepath.Join(d.Cwd, link)); err != nil {
			t.Fatal(err)
		}
	}
	rules := []string{"Edit", "Write", "Edit(//**)", "Bash(npm *)", "Bash(tee *)"}
	for want, paths := range map[bool][]string{
		true: {".git", ".git/config", "sub/.git/hooks/x", ".GIT/config", ".config/git/config", ".vscode/x", ".idea/x", ".husky/x", ".cargo/x", ".devcontainer/x", ".yarn/x", ".mvn/x",
			".claude/settings.json", ".pi/x", "~/.agents/x", ".gitconfig", ".gitmodules", ".bashrc", "~/.zshenv", ".profile", ".envrc", ".npmrc", ".yarnrc.yml", ".pnp.cjs", "bunfig.toml",
			".bazelrc", ".pre-commit-config.yaml", "lefthook.yml", "a/gradle-wrapper.properties", ".devcontainer.json", ".ripgreprc", "pyrightconfig.json", ".mcp.json",
			d.Agent + "/x", ".gitcon\ufb01g", ".con\ufb01g/git/config", ".hu\u017fky/x", strings.ToUpper(d.Agent) + "/x", "hooks/pre-commit", "settings", "sub/../.git/x"},
		false: {"a", ".github/x", ".gitignore", "git/x", ".env", ".config/x", "bashrc", ".claude/worktrees/x/a", "/tmp/x"},
	} {
		for _, path := range paths {
			if got := Protected(path, d); got != want {
				t.Errorf("%s: protected %v, want %v", path, got, want)
			}
			if got := AllowedFile(rules, "Write", path, d); got == want {
				t.Errorf("%s: a write is allowed %v, want %v", path, got, !want)
			}
			if path[0] == '~' {
				continue
			}
			for _, command := range []string{"npm x > " + path, "npm x | tee -a " + path} {
				if missing, got := AllowedCommand(rules, command, d); got == want {
					t.Errorf("%s: allowed %v, missing %q, want %v", command, got, missing, !want)
				}
			}
		}
	}
	if !AllowedFile([]string{"Read"}, "Read", ".git/config", d) {
		t.Error("a protected path is not read")
	}
}

func TestTeeByItsPathWritesWhereTeeDoes(t *testing.T) {
	if _, got := AllowedCommand([]string{"Bash(npm *)", "Bash(/usr/bin/tee *)"}, "npm x | /usr/bin/tee .git/x", project(t)); got {
		t.Error("a protected path is written")
	}
}

func TestCommandsReadThroughLinksOnlyInside(t *testing.T) {
	d := project(t)
	if err := os.Symlink("../../home/.ssh/id", filepath.Join(d.Cwd, "deep/\u00e9")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"-n", "deep/vault/b"} {
		if err := os.WriteFile(filepath.Join(d.Cwd, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	allowed := map[string]bool{
		"cat plain.txt sub/link": true, "cat sub/pl*": true, "cat deep/*/a": true, "cat none*": true, "ls ./sub/*": true, "cat " + d.Cwd + "/sub/*.txt": true, "git log": true,
		"cat keys/id": false, "cat deep/??": false, "cat sub/plain.t?t": true, "diff plain.txt sub/plain.txt": true, "diff sub deep": false, "diff plain.txt sub": false, "diff -N sub/ deep": false, "diff su* dee*": false, "diff plain.txt su?": false, "diff plain.txt sub/pl*": false, "cat */id": false, "cat k*": false, "ls *": false, "head /etc/host*": false, "cat [a-p]*": false, "cd keys && ls": false, "cd sub && cat ../keys/id": false,
	}
	for command, want := range allowed {
		if missing, got := AllowedCommand(nil, command, d); got != want {
			t.Errorf("%s: allowed %v, missing %q, want %v", command, got, missing, want)
		}
	}
	for command, want := range map[string]bool{
		"npm x | tee out.log": true, "npm x | tee -a -- a b": true, "npm x | tee": true, "cd sub && npm x | tee a": true, "npm x | tee " + d.Home + "/logs/x": true,
		"npm x | tee ../x": false, "npm x | tee a -a": false, "npm x | tee /etc/x": false, "npm x | tee keys/x": false, "npm x | tee $x": false, "npm x | tee a*": false, "npm x | tee ~/logs/x": false,
		"npm x | nohup tee ../x": false, "npm x | xargs tee": false, "npm x | tee --output-error=x ../y": false, "npm x | tee -- -a ../x": false,
	} {
		if missing, got := AllowedCommand([]string{"Bash(npm *)", "Bash(tee *)", "Bash(cd *)", "Edit(~/logs/**)"}, command, d); got != want {
			t.Errorf("%s: allowed %v, missing %q, want %v", command, got, missing, want)
		}
	}
	// Git runs what the configuration of a directory laid out as a repository names.
	if err := os.WriteFile(filepath.Join(d.Cwd, "HEAD"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, got := AllowedCommand(nil, "git log", d); got {
		t.Error("git is not asked about in a directory that is itself a repository")
	}
}
