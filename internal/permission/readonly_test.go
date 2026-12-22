package permission

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestReadOnlyCommandsNeedNoRule(t *testing.T) {
	dirs := Dirs{Cwd: "/w", Home: "/home"}
	inside := func(path string) bool { return strings.HasPrefix(filepath.Clean(path)+"/", "/w/") }
	for want, commands := range map[bool][]string{
		true: {
			"ls", "ls -la src *.ts .github/*", "cat a 'b c' /w/x", "head -n 5 a", "tail -20 a", "wc -l a", "stat -f %m a", "du -sh .", "diff -u a b", "pwd", "pwd -P",
			"echo a \"exit $?\"", "which node", "which -a node", "ls 2>/dev/null", "ls | head -3", "NODE_ENV=x timeout 5 ls", "npm test && ls",
			"grep -rn '^a$' src", "grep /api/ src", "grep -A 3 /api/ src", "grep -e a src", "grep a* src", "grep --include='*.go' -r a", "grep -nA3 '\\.x' src",
			"find . -name '*.go' -not -path './x/*'", "find src \\( -type f -o -type l \\) -print0", "find -L . -mtime -7", "find",
			"git status", "git --no-pager log --oneline -5 main..HEAD", "git diff HEAD~3 -- src", "git show HEAD:a", "git rev-parse --show-toplevel", "git ls-files",
			"cd src && ls", "cd src && cat ./a", "cd /w && git status", "cd . ; git log",
		},
		false: {
			// Not in the set, or not by its plain name.
			"rm x", "sort a", "sed -n p a", "env", "tee a", "/tmp/ls", "\\ls", "npm test | xargs ls", "FOO=x ls", "PATH=. ls", "export A=b", "NODE_ENV=x",
			// Paths outside, or that the text does not show.
			"cat ../x", "cat /etc/passwd", "cat ~/x", "cat \\../x", "ls ..", "ls /w/../x", "cat \"$x\"", "cat $x", "cat {a,../b}", "ls .*", "ls */../../x", "ls ../*",
			"grep a /etc/passwd", "grep -e a /etc/passwd", "grep -ea /etc/passwd", "grep -A 3 a /etc/passwd", "grep -r .*", "grep --regexp=a /etc/passwd", "find / -name x", "find src /etc -name x",
			"diff a /etc/passwd", "wc -- /etc/passwd", "git diff /etc/passwd a", "git diff --no-index a ../b", "echo $SECRET", "echo /etc/*", "echo $(rm x)", "ls $(rm x)",
			// Options that write, run a program or read a list of files.
			"find . -delete", "find . -exec rm x ';'", "find . -execdir rm x +", "find . -ok rm x ';'", "find . -fprint x", "find . -fls x", "find -files0-from x", "find . \\-delete",
			"find . -name *", "find . -newer /etc/x", "grep -f x a", "grep -rf x a", "grep --file=x a", "grep --fi=x a", "wc --files0-from=x", "wc --fil=x", "du -X x", "du --files0-from=x",
			"diff --to-file=/x a", "diff -l a b", "which -i ls", "which --read-alias ls",
			"git", "git push", "git -c core.pager=x log", "git -C .. log", "git --git-dir=x log", "git diff --output=x", "git diff --outp=x", "git log --ext-diff", "git diff --ext",
			"git diff -O/etc/x", "git log *", "git log $x", "git branch -D x",
			// After a move.
			"cd", "cd -", "cd ..", "cd /etc", "cd $x", "cd src/..", "cd /etc && ls", "cd src && git status", "cd src && cat ../../x", "cd src && ls > /dev/tcp/a/1", "cd ../w && ls",
			"while npm x; do cd src; done; ls", "pushd src; ls", "f() { cd src; }; ls",
			"ls > x", "cat < x",
		},
	} {
		for _, command := range commands {
			if missing, allowed := AllowedCommand([]string{"Bash(npm *)"}, command, dirs, inside); allowed != want {
				t.Errorf("%q: allowed %v, missing %q, want %v", command, allowed, missing, want)
			}
		}
	}
	// A rule may take the shell where reading needs an answer.
	for command, want := range map[string]bool{
		"cd /etc; cat passwd": false, "cd /etc; cat /w/a": true, "cd /etc; echo a": true, "cd $x; ls": false, "cd /w; ls": true, "eval npm; cat a": false, "eval npm; pwd": true,
	} {
		if missing, allowed := AllowedCommand([]string{"Bash(cd *)", "Bash(eval *)"}, command, dirs, inside); allowed != want {
			t.Errorf("%q: allowed %v, missing %q, want %v", command, allowed, missing, want)
		}
	}
	if _, allowed := AllowedCommand(nil, "ls", dirs, nil); allowed {
		t.Error("ls is allowed with no directory to read")
	}
}
