package risk

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheFloorIgnoresDocumentsWhoseTasksAreClosed(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	write("x")
	git("add", ".")
	git("commit", "-qm", "x")
	base := git("rev-parse", "HEAD")
	git("switch", "-qc", "feat/x")
	write("SKILL.md")
	git("add", ".")
	git("commit", "-qm", "y")
	for _, c := range []struct {
		mark string
		warn bool
	}{{" ", true}, {"?", true}, {"-", false}, {"x", false}} {
		src := "---\ntask: x\nbranch: feat/x\nbase-commit: " + base + "\n---\n\n## Specs\n\n- S1 [test]: a.\n\n## Tasks\n\n- [" + c.mark + "] T1 S1 a: a. Route: inline.\n"
		if got := FloorWarnings(dir, []byte(src)); (len(got) > 0) != c.warn {
			t.Errorf("[%s]: warnings %v, want any = %v", c.mark, got, c.warn)
		}
	}
}
