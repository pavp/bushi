package pi

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestTheExtension(t *testing.T) { runNodeTests(t, "package/index.test.mjs") }

func TestTheAgentSessions(t *testing.T) { runNodeTests(t, "package/agents.test.mjs") }

// runNodeTests runs the extension's own tests, which need a Node that runs TypeScript, as Pi's does.
func runNodeTests(t *testing.T, file string) {
	t.Helper()
	out, err := exec.Command("node", "--version").Output()
	have, ok := parseVersion(strings.TrimPrefix(string(out), "v"))
	if err != nil || !ok || less(have, [3]int{22, 18, 0}) {
		if os.Getenv("CI") != "" {
			t.Fatalf("node 22.18 or later is needed: %q, %v", out, err)
		}
		t.Skipf("node 22.18 or later is needed: %q, %v", out, err)
	}
	// Reading the files makes them inputs of Go's test cache, which does not see what node reads.
	for _, name := range []string{file, "package/index.ts", "package/jobs.ts", "package/agents.ts"} {
		if _, err := os.ReadFile(name); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("node", "--test", "--test-reporter=tap", file)
	cmd.Env = append(os.Environ(), "TMPDIR="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
