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

func TestSameCompareRefusesAnUnusableMarkersFile(t *testing.T) {
	dir := t.TempDir()
	writeIn(t, dir, "empty", "login.aria.txt\t\n")
	side := map[string]string{"login.aria.txt": "Sign in"}
	for name, c := range map[string]struct{ present, want string }{
		"missing file": {filepath.Join(dir, "absent"), "not valid: cannot read the markers file"},
		"empty marker": {filepath.Join(dir, "empty"), "not valid: empty marker for login.aria.txt"},
	} {
		out, code := sameCompare(t, side, side, "--present", c.present)
		if code != 2 || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit %d, output %q", name, code, out)
		}
	}
}

// pixelProject returns a project folder whose stub pixelmatch counts no differences and whose stub pngjs
// reads a 1x1 image from any bytes that start with the PNG signature and throws on anything else.
func pixelProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{
		"node_modules/pixelmatch/index.js": "module.exports = () => 0;\n",
		"node_modules/pngjs/index.js": "const sig = Buffer.from([0x89, 0x50, 0x4e, 0x47]);\n" +
			"exports.PNG = { sync: { read(b) { if (!b.subarray(0, 4).equals(sig)) throw new Error(\"Invalid file signature\"); return { width: 1, height: 1, data: Buffer.alloc(4) }; } } };\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		writeIn(t, filepath.Dir(p), filepath.Base(p), body)
	}
	return dir
}

func TestSamePixelsRefusesWhatItCannotCompare(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not on PATH")
	}
	script := evidenceScript(t, "scripts/same-pixels.mjs")
	png := "\x89PNG\r\n\x1a\n"
	for name, c := range map[string]struct {
		base, branch map[string]string
		args         []string
		code         int
		want         string
	}{
		"missing branch folder": {map[string]string{"a.png": png}, nil, []string{"base", "branch"}, 2, "not valid:"},
		"corrupt png":           {map[string]string{"a.png": png}, map[string]string{"a.png": "junk"}, []string{"base", "branch"}, 2, "not valid:"},
		"threshold first":       {map[string]string{"a.png": png}, map[string]string{"a.png": png}, []string{"--threshold", "5", "base", "branch"}, 0, "compared 1 images: 1 under 5%"},
	} {
		dir := pixelProject(t)
		for side, files := range map[string]map[string]string{"base": c.base, "branch": c.branch} {
			if files == nil {
				continue
			}
			if err := os.MkdirAll(filepath.Join(dir, side), 0o755); err != nil {
				t.Fatal(err)
			}
			for f, body := range files {
				writeIn(t, filepath.Join(dir, side), f, body)
			}
		}
		cmd := exec.Command("node", append([]string{script}, c.args...)...)
		cmd.Dir = dir
		out, _ := cmd.CombinedOutput()
		if cmd.ProcessState.ExitCode() != c.code || !strings.Contains(string(out), c.want) {
			t.Errorf("%s: exit %d, output %q", name, cmd.ProcessState.ExitCode(), out)
		}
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

// stubPlaywright is a playwright module whose pages report 140 pixels of horizontal overflow, caused by
// table.wide, below 600 pixels of width and none above, so the capture script runs without a browser.
const stubPlaywright = `exports.chromium = { launch: async () => ({
  close: async () => {},
  newContext: async (o) => ({
    addInitScript: async () => {},
    close: async () => {},
    newPage: async () => ({
      clock: { install: async () => {} },
      on: () => {},
      goto: async () => {},
      addStyleTag: async () => {},
      click: async () => {},
      fill: async () => {},
      keyboard: { press: async () => {} },
      waitForLoadState: async () => {},
      locator: () => ({ ariaSnapshot: async () => '- heading "Tenants"' }),
      content: async () => "<h1>Tenants</h1>",
      evaluate: async () => o.viewport.width < 600 ? { overflow: 140, offenders: ["table.wide"] } : { overflow: 0, offenders: [] },
      screenshot: async ({ path }) => require("fs").writeFileSync(path, "png"),
      close: async () => {},
    }),
  }),
}) };
`

func captureWithStub(t *testing.T, flows string) (string, int, string) {
	t.Helper()
	project := t.TempDir()
	pw := filepath.Join(project, "node_modules", "playwright")
	if err := os.MkdirAll(pw, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{filepath.Join(pw, "index.js"): stubPlaywright, filepath.Join(project, "package.json"): "{}", filepath.Join(project, "flows.json"): flows} {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(project, "out")
	cmd := exec.Command("node", evidenceScript(t, "scripts/capture-web.mjs"), "flows.json", out)
	cmd.Dir = project
	log, _ := cmd.CombinedOutput()
	return out, cmd.ProcessState.ExitCode(), string(log)
}

func TestCaptureWebWritesEachViewportAndItsOverflow(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not on PATH")
	}
	out, code, log := captureWithStub(t, `{"viewports": [[1280, 800], [375, 812]], "flows": [{"flow": "tenants", "screens": [{"name": "list", "path": "/", "present": "Tenants"}]}]}`)
	if code != 0 {
		t.Fatalf("exit %d, output %q", code, log)
	}
	for file, want := range map[string]string{
		"list.layout.txt":     "overflow 0\n",
		"list-375.layout.txt": "overflow 140\ntable.wide\n",
		"list.aria.txt":       "Tenants",
		"list-375.aria.txt":   "Tenants",
		"list.png":            "png",
		"list-375.png":        "png",
	} {
		b, err := os.ReadFile(filepath.Join(out, "tenants", file))
		if err != nil || !strings.Contains(string(b), want) {
			t.Errorf("%s: %q, %v; want %q", file, b, err, want)
		}
	}
}

func TestCaptureWebKeepsOneViewportNamesForTheViewportKey(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not on PATH")
	}
	out, code, log := captureWithStub(t, `{"viewport": [1440, 900], "flows": [{"flow": "tenants", "screens": [{"name": "list", "path": "/", "present": "Tenants"}]}]}`)
	if code != 0 {
		t.Fatalf("exit %d, output %q", code, log)
	}
	entries, err := os.ReadDir(filepath.Join(out, "tenants"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if got := strings.Join(names, " "); got != "list.aria.txt list.layout.txt list.png list.requests.txt" {
		t.Errorf("files %q", got)
	}
}
