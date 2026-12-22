package pi

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestTheExtension runs the extension's own tests, which need a Node that runs TypeScript, as Pi's does.
func TestTheExtension(t *testing.T) {
	out, err := exec.Command("node", "--version").Output()
	have, ok := parseVersion(strings.TrimPrefix(string(out), "v"))
	if err != nil || !ok || less(have, [3]int{22, 18, 0}) {
		if os.Getenv("CI") != "" {
			t.Fatalf("node 22.18 or later is needed: %q, %v", out, err)
		}
		t.Skipf("node 22.18 or later is needed: %q, %v", out, err)
	}
	// Reading the file makes it an input of Go's test cache, which does not see what node reads.
	if _, err := os.ReadFile("package/index.test.mjs"); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "--test", "--test-reporter=tap", "package/index.test.mjs")
	cmd.Env = append(os.Environ(), "TMPDIR="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
