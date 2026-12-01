package content

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// sameCompare writes the rendered comparator and the two sides into a temp folder and runs it.
func sameCompare(t *testing.T, base, branch map[string]string, extra ...string) (string, int) {
	t.Helper()
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, f := range skillByName(t, skills, "bushi-evidence").Files {
		if f.Path == "scripts/same-compare.sh" {
			if err := os.WriteFile(filepath.Join(dir, "same-compare.sh"), []byte(f.Content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	for side, files := range map[string]map[string]string{"base": base, "branch": branch} {
		if err := os.MkdirAll(filepath.Join(dir, side), 0o755); err != nil {
			t.Fatal(err)
		}
		for name, body := range files {
			p := filepath.Join(dir, side, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := exec.Command("sh", append([]string{"same-compare.sh", "base", "branch"}, extra...)...)
	cmd.Dir = dir
	out, _ := cmd.CombinedOutput()
	return string(out), cmd.ProcessState.ExitCode()
}

func writeIn(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// evidenceScript writes one rendered bushi-evidence script into a temp folder and returns its path.
func evidenceScript(t *testing.T, name string) string {
	t.Helper()
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), filepath.Base(name))
	for _, f := range skillByName(t, skills, "bushi-evidence").Files {
		if f.Path == name {
			if err := os.WriteFile(p, []byte(f.Content), 0o644); err != nil {
				t.Fatal(err)
			}
			return p
		}
	}
	t.Fatalf("bushi-evidence has no %s", name)
	return ""
}

func TestWebScriptsParseAndStopWithoutTheProjectTools(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not on PATH")
	}
	for _, c := range []struct{ script, args, want string }{
		{"scripts/capture-web.mjs", "flows.json out", "playwright is not installed in this project"},
		{"scripts/same-pixels.mjs", "base branch", "no pixel comparator in this project"},
	} {
		p := evidenceScript(t, c.script)
		if out, err := exec.Command("node", "--check", p).CombinedOutput(); err != nil {
			t.Errorf("%s does not parse: %v %s", c.script, err, out)
		}
		cmd := exec.Command("node", append([]string{p}, strings.Fields(c.args)...)...)
		cmd.Dir = t.TempDir()
		out, _ := cmd.CombinedOutput()
		if cmd.ProcessState.ExitCode() != 3 || !strings.Contains(string(out), c.want) {
			t.Errorf("%s without the project tools: exit %d, output %q", c.script, cmd.ProcessState.ExitCode(), out)
		}
	}
}

func TestSameCompareFindsIdenticalSides(t *testing.T) {
	side := map[string]string{"teams/list.aria.txt": "list\n", "cli/help.txt": "usage\n--- exit 0\n", "teams/list.png": "png"}
	out, code := sameCompare(t, side, side)
	if code != 0 || !strings.Contains(out, "compared 3 files: 2 identical, 0 differ, 1 not compared") || !strings.Contains(out, "not compared: teams/list.png") {
		t.Errorf("exit %d, output %q", code, out)
	}
}

func TestSameCompareListsWhatDiffers(t *testing.T) {
	out, code := sameCompare(t, map[string]string{"cli/help.txt": "usage\n"}, map[string]string{"cli/help.txt": "usage: new\n"})
	if code != 1 || !strings.Contains(out, "differs: cli/help.txt") || !strings.Contains(out, "0 identical, 1 differ") {
		t.Errorf("exit %d, output %q", code, out)
	}
}

func TestSameCompareAppliesMasks(t *testing.T) {
	dir := t.TempDir()
	writeIn(t, dir, "masks", "s/id-[0-9]+/id-N/g\n")
	out, code := sameCompare(t, map[string]string{"a.txt": "created id-17\n"}, map[string]string{"a.txt": "created id-42\n"}, "--masks", filepath.Join(dir, "masks"))
	if code != 0 || !strings.Contains(out, "1 identical") {
		t.Errorf("exit %d, output %q", code, out)
	}
}

func TestSameCompareRefusesAVacuousComparison(t *testing.T) {
	dir := t.TempDir()
	writeIn(t, dir, "present", "login.aria.txt\tSign in\n")
	for name, c := range map[string]struct {
		base, branch map[string]string
		extra        []string
		want         string
	}{
		"empty sides":     {map[string]string{}, map[string]string{}, nil, "the base side is empty"},
		"different files": {map[string]string{"a.txt": "x"}, map[string]string{"b.txt": "x"}, nil, "the two sides hold different files"},
		"missing marker":  {map[string]string{"login.aria.txt": "Error"}, map[string]string{"login.aria.txt": "Error"}, []string{"--present", filepath.Join(dir, "present")}, "marker \"Sign in\" missing"},
	} {
		out, code := sameCompare(t, c.base, c.branch, c.extra...)
		if code != 2 || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, output %q", name, code, out)
		}
	}
}
