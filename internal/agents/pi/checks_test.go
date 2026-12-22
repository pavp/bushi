package pi

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// healthy is a Pi install as Bushi leaves it, checked from a project with nothing of its own.
func healthy(t *testing.T) Adapter {
	t.Helper()
	a := Adapter{Dir: t.TempDir(), Home: t.TempDir(), Cwd: t.TempDir(), Version: version(MinVersion, nil)}
	put(t, filepath.Join(a.Dir, "settings.json"), `{"packages": ["npm:other", "bushi/package"]}`)
	put(t, filepath.Join(a.Dir, "bushi", "package", "package.json"), "{}")
	put(t, filepath.Join(a.Cwd, ".git", "HEAD"), "")
	return a
}

func findingOf(t *testing.T, a Adapter, id string) check.Finding {
	t.Helper()
	var got []check.Finding
	for _, f := range check.For(a.RuntimeChecks("/opt/bin/bushi"), check.Doctor) {
		if f.ID == id {
			got = append(got, f)
		}
	}
	if len(got) != 1 {
		t.Fatalf("%d %s findings, want 1: %+v", len(got), id, got)
	}
	return got[0]
}

func TestAHealthyPiInstallPassesEveryCheckAndInstallWarnsOfNothing(t *testing.T) {
	a := healthy(t)
	for _, id := range []string{"pi-version", "pi-package", "pi-project-package", "pi-skill-collision"} {
		if f := findingOf(t, a, id); f.Level != check.OK {
			t.Errorf("%s = %s %s", id, f.Level, f.Text())
		}
	}
	if warns := check.For(a.RuntimeChecks("/opt/bin/bushi"), check.Install); len(warns) != 0 {
		t.Errorf("install would warn: %+v", warns)
	}
}

func TestDoctorFailsWithoutASupportedPi(t *testing.T) {
	for _, tc := range []struct {
		name, remedy string
		version      func(context.Context) (string, error)
	}{
		{"missing", InstallCommand, version("", exec.ErrNotFound)},
		{"older", "pi update", version("1.9.9", nil)},
		{"unreadable", "check that pi runs", version("no version", nil)},
	} {
		a := healthy(t)
		a.Version = tc.version
		if f := findingOf(t, a, "pi-version"); f.Level != check.Fail || !strings.Contains(f.Remedy, tc.remedy) || strings.Contains(f.Text(), "this install") {
			t.Errorf("%s: %s %q fix %q, want fail with %q", tc.name, f.Level, f.Message, f.Remedy, tc.remedy)
		}
	}
}

func TestDoctorFailsWhenThePackageEntryPointsNowhere(t *testing.T) {
	a := healthy(t)
	pkg := filepath.Join(a.Dir, "bushi", "package")
	if err := os.RemoveAll(pkg); err != nil {
		t.Fatal(err)
	}
	if f := findingOf(t, a, "pi-package"); f.Level != check.Fail || !strings.Contains(f.Message, pkg) || f.Remedy == "" {
		t.Errorf("finding = %s %s, want a fail naming %s", f.Level, f.Text(), pkg)
	}
}

func TestDoctorFailsWhenPiIsNotToldToLoadThePackage(t *testing.T) {
	a := healthy(t)
	put(t, filepath.Join(a.Dir, "settings.json"), `{"packages": ["npm:other"]}`)
	if f := findingOf(t, a, "pi-package"); f.Level != check.Fail {
		t.Errorf("finding = %s %s, want a fail", f.Level, f.Text())
	}
}

func TestDoctorWarnsWhenTheEntryFiltersThePackage(t *testing.T) {
	a := healthy(t)
	put(t, filepath.Join(a.Dir, "settings.json"), `{"packages": [{"source": "./bushi/package", "extensions": []}]}`)
	if f := findingOf(t, a, "pi-package"); f.Level != check.Warn || !strings.Contains(f.Message, "extensions") {
		t.Errorf("finding = %s %s, want a warning naming the filtered extensions", f.Level, f.Text())
	}
	put(t, filepath.Join(a.Dir, "settings.json"), `{"packages": [{"source": "bushi/package", "autoload": false}]}`)
	if f := findingOf(t, a, "pi-package"); f.Level != check.Warn || !strings.Contains(f.Message, "autoload") {
		t.Errorf("finding = %s %s, want a warning naming autoload", f.Level, f.Text())
	}
}

func TestDoctorWarnsWhenAProjectEntryReplacesThePackage(t *testing.T) {
	a := healthy(t)
	settings := filepath.Join(a.Cwd, ".pi", "settings.json")
	put(t, settings, `{"packages": [{"source": "`+filepath.Join(a.Dir, "bushi", "package")+`", "skills": []}]}`)
	if f := findingOf(t, a, "pi-project-package"); f.Level != check.Warn || !strings.Contains(f.Message, settings) {
		t.Errorf("finding = %s %s, want a warning naming %s", f.Level, f.Text(), settings)
	}
	a.Home = filepath.Dir(a.Dir)
	put(t, settings, `{"packages": ["~/`+filepath.Base(a.Dir)+`/bushi/package"]}`)
	if f := findingOf(t, a, "pi-project-package"); f.Level != check.Warn {
		t.Errorf("a ~ entry: %s %s, want a warning", f.Level, f.Text())
	}
	put(t, settings, `{"packages": ["bushi/package"]}`)
	if f := findingOf(t, a, "pi-project-package"); f.Level != check.OK {
		t.Errorf("a project package at another path: %s %s, want ok", f.Level, f.Text())
	}
}

func TestDoctorWarnsAboutSkillsPiLoadsInsteadOfBushis(t *testing.T) {
	for _, tc := range []struct {
		name string
		dir  func(Adapter) string
	}{
		{"agent directory", func(a Adapter) string { return filepath.Join(a.Dir, "skills") }},
		{"shared user skills", func(a Adapter) string { return filepath.Join(a.Home, ".agents", "skills") }},
		{"project", func(a Adapter) string { return filepath.Join(a.Cwd, ".pi", "skills") }},
		{"repository root above the working directory", func(a Adapter) string { return filepath.Join(filepath.Dir(a.Cwd), ".agents", "skills") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := healthy(t)
			if strings.HasPrefix(tc.name, "repository root") {
				a.Cwd = filepath.Join(a.Cwd, "sub")
			}
			skill := filepath.Join(tc.dir(a), "bushi-evidence")
			put(t, filepath.Join(skill, "SKILL.md"), "---\nname: bushi-evidence\n---\n")
			put(t, filepath.Join(tc.dir(a), "mine", "SKILL.md"), "---\nname: mine\n---\n")
			if f := findingOf(t, a, "pi-skill-collision"); f.Level != check.Warn || !strings.Contains(f.Message, skill) || strings.Contains(f.Message, "mine") {
				t.Errorf("finding = %s %s, want a warning naming only %s", f.Level, f.Text(), skill)
			}
		})
	}
}

func TestDoctorFailsWhenTheExtensionCannotRunBushi(t *testing.T) {
	a := healthy(t)
	settings := filepath.Join(a.Dir, "bushi", "package", "bushi.json")
	bin := filepath.Join(t.TempDir(), "bushi")
	put(t, bin, "")
	put(t, settings, `{"bin":"`+bin+`"}`)
	if f := findingOf(t, a, "pi-bushi-binary"); f.Level != check.Fail || !strings.Contains(f.Message, bin) || f.Remedy != "run bushi install" {
		t.Errorf("a bushi that is not executable: %+v", f)
	}
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if f := findingOf(t, a, "pi-bushi-binary"); f.Level != check.OK {
		t.Errorf("a bushi that runs: %+v", f)
	}
	for _, text := range []string{"{", `{"bin":"` + bin + `-gone"}`} {
		put(t, settings, text)
		if f := findingOf(t, a, "pi-bushi-binary"); f.Level != check.Fail {
			t.Errorf("%s: %+v", text, f)
		}
	}
}

func TestDoctorReportsPermissionRulesThatDoNotApply(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		level         check.Level
		says          string
	}{
		{"deny rules only", `{"permissions":{"deny":["WebSearch","Bash(x)"]}}`, check.OK, "2 deny rules"},
		{"missing", "", check.Warn, "base rules"},
		{"unreadable", "{", check.Warn, "asks as in default mode"},
		{"no deny list", `{"permissions":{"defaultMode":"dontAsk"}}`, check.Warn, "no permissions.deny list"},
		{"deny and ask", `{"permissions":{"ask":["Read","Edit"],"deny":["Bash(x)"]}}`, check.OK, "1 deny rules and 2 ask rules apply"},
		{"default mode", `{"permissions":{"defaultMode":"default","allow":["Bash(ls)"],"deny":[]}}`, check.OK, "in default mode, with 0 deny, 0 ask and 1 allow rules"},
		{"unknown mode", `{"permissions":{"defaultMode":"plan","deny":[]}}`, check.Warn, `"plan"`},
		{"a rule that never applies", `{"permissions":{"defaultMode":"default","allow":["Bash(export *)"],"deny":[]}}`, check.Warn, "Bash(export *)"},
		{"an allow rule without effect", `{"permissions":{"defaultMode":"default","allow":["Write(a)"],"deny":[]}}`, check.Warn, "allow rule Write(a)"},
		{"a deny rule without effect", `{"permissions":{"deny":["Bash(x)","bash(rm *)"]}}`, check.Warn, "deny rule bash(rm *)"},
		{"allow", `{"permissions":{"allow":["Bash(ls)"],"ask":["Read","Edit"],"deny":[]}}`, check.Warn, "1 allow rules, which have no effect"},
	} {
		a := healthy(t)
		if tc.content != "" {
			put(t, filepath.Join(a.Dir, "bushi", "permissions.json"), tc.content)
		}
		if f := findingOf(t, a, "pi-permissions"); f.Level != tc.level || !strings.Contains(f.Text(), tc.says) {
			t.Errorf("%s: %s %s", tc.name, f.Level, f.Text())
		}
	}
}
