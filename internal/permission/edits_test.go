package permission

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAcceptEditsRunsFileCommandsInTheWorkingDirectory(t *testing.T) {
	d := project(t)
	d.AcceptEdits = true
	for _, dir := range []string{"repo/.git", "into"} {
		if err := os.MkdirAll(filepath.Join(d.Cwd, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../../home/.ssh/id", filepath.Join(d.Cwd, "into/plain.txt")); err != nil {
		t.Fatal(err)
	}
	for want, commands := range map[bool][]string{
		true: {"mkdir -p a/b", "touch a b", "rm -rf sub", "rm -f -- plain.txt", "rmdir sub", "mv plain.txt sub/x", "mv plain.txt open.txt sub", "cp plain.txt copy.txt", "cp -p plain.txt sub",
			"sed -i '' 's/a/b/g' plain.txt", "sed -i -e 's|a|b|' -e 3d plain.txt", "sed -n '1,5p' plain.txt", "sed -E 's/(a)/\\1/' plain.txt", "cd sub && rm plain.txt", "timeout 5 mkdir a",
			"LANG=C rm plain.txt", "echo x > out.txt", "cat plain.txt >> sub/y && rm open.txt", "rm " + d.Cwd + "/plain.txt"},
		false: {"mkdir ../a", "mkdir -m 777 a", "touch -r ../x a", "rm -rf .", "rm -rf " + d.Cwd, "rm -rf ..", "rm -rf ~", "rm -rf ~/x", "rm -rf $x", "rm *", "rm keys/id", "rm -rf repo", "mv repo x", "rm plain.txt -rf",
			"rm .git/config", "mv plain.txt .git/hooks/x", "mv .npmrc x", "cp plain.txt into", "cp plain.txt keys", "cp keys/id x", "cp -R sub x", "cp sub x", "cp plain.txt", "mv plain.txt ../x",
			"cp -t sub plain.txt", "sed -i '' 's/a/b/e' plain.txt", "sed -i '' 's/a/b/w x' plain.txt", "sed '1w x' plain.txt", "sed 1e plain.txt", "sed -f x plain.txt", "sed -i '' s/a/b/ keys/id",
			"sed -i.bak s/a/b/ plain.txt", "sed -i '' s/a/b/ .npmrc", "echo x > .npmrc", "echo x > ../y", "npm test", "ln -s /etc x", "chmod +x a", "tee a", "cd .. && rm x"},
	} {
		for _, command := range commands {
			if missing, got := AllowedCommand(nil, command, d); got != want {
				t.Errorf("%s: allowed %v, missing %q, want %v", command, got, missing, want)
			}
		}
	}
	for path, want := range map[string]bool{"a": true, "sub/link": true, "../a": false, "keys/id": false, ".git/config": false, ".pi/x": false} {
		if got := AllowedFile(nil, "Write", path, d); got != want {
			t.Errorf("write %s: %v, want %v", path, got, want)
		}
	}
	d.AcceptEdits = false
	for _, command := range []string{"mkdir a", "rm plain.txt", "sed -i '' s/a/b/ plain.txt", "echo x > out.txt"} {
		if _, got := AllowedCommand([]string{"Read"}, command, d); got {
			t.Errorf("%s runs in a mode that asks about edits", command)
		}
	}
}
