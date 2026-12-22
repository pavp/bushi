package pi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/content"
)

// RuntimeChecks reports what keeps Pi from loading Bushi as installed; all are doctor's, since Preflight
// already refuses the install that could not work.
func (a Adapter) RuntimeChecks(bushiPath string) []check.Finding {
	return append([]check.Finding{a.versionFinding(), a.packageFinding(), a.binaryFinding(), a.permissionsFinding(), a.projectPackageFinding(), a.skillCollisionFinding()}, a.webLimitsFindings()...)
}

func finding(id string, level check.Level, message, remedy string) check.Finding {
	return check.Finding{ID: id, Level: level, Consumers: []check.Consumer{check.Doctor}, Message: message, Remedy: remedy}
}

func (a Adapter) versionFinding() check.Finding {
	if problem, remedy := a.versionProblem(); problem != "" {
		return finding("pi-version", check.Fail, problem, remedy)
	}
	return finding("pi-version", check.OK, "pi is "+MinVersion+" or later", "")
}

// versionProblem says why Bushi does not support the pi on PATH and what fixes it; both are empty when it does.
func (a Adapter) versionProblem() (problem, remedy string) {
	out, err := a.Version(context.Background())
	if errors.Is(err, exec.ErrNotFound) {
		return "pi is not installed or not on PATH", "install it with " + InstallCommand
	}
	if err != nil {
		return fmt.Sprintf("cannot read the Pi version (pi --version: %v)", err), "check that pi runs"
	}
	have, ok := parseVersion(out)
	if !ok {
		return fmt.Sprintf("cannot read the Pi version from %q", out), "check that pi runs"
	}
	floor, _ := parseVersion(MinVersion)
	if less(have, floor) {
		return fmt.Sprintf("pi %d.%d.%d is older than %s, the oldest version Bushi supports", have[0], have[1], have[2], MinVersion), "run pi update"
	}
	return "", ""
}

// packageFinding checks the entry and the directory it names, since Pi skips a missing local package silently.
func (a Adapter) packageFinding() check.Finding {
	settings := filepath.Join(a.Dir, "settings.json")
	entry, ok := a.bushiEntry(settings)
	if !ok {
		return finding("pi-package", check.Fail, settings+" does not list Bushi's package, so Pi loads nothing of Bushi", "run bushi install")
	}
	if _, err := os.Stat(filepath.Join(a.packageDir(), "package.json")); err != nil {
		return finding("pi-package", check.Fail, fmt.Sprintf("%s lists Bushi's package, but %s is missing or incomplete and Pi skips it silently", settings, a.packageDir()), "run bushi install")
	}
	if len(entry.filters) > 0 {
		return finding("pi-package", check.Warn, fmt.Sprintf("%s sets %s on Bushi's package, so Pi may load only part of Bushi", settings, strings.Join(entry.filters, " and ")), "leave only the source in that entry to load all of Bushi")
	}
	return finding("pi-package", check.OK, "Pi loads "+a.packageDir(), "")
}

// binaryFinding checks the bushi the extension runs, since without it Pi goes on with no guard.
func (a Adapter) binaryFinding() check.Finding {
	path := filepath.Join(a.packageDir(), relaySettings)
	var relay struct{ Bin string }
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &relay)
	}
	if err == nil {
		_, err = exec.LookPath(relay.Bin)
	}
	if err != nil {
		return finding("pi-bushi-binary", check.Fail, fmt.Sprintf("Pi cannot run the bushi that %s names, so none of Bushi's checks run there: %v", path, err), "run bushi install")
	}
	return finding("pi-bushi-binary", check.OK, "Pi runs "+relay.Bin, "")
}

func (a Adapter) projectPackageFinding() check.Finding {
	if a.Cwd != "" {
		settings := filepath.Join(a.Cwd, ".pi", "settings.json")
		if _, ok := a.bushiEntry(settings); ok {
			return finding("pi-project-package", check.Warn, settings+" lists Bushi's package too, and once Pi trusts this project that entry overrides yours", "remove it from "+settings+" to load Bushi as installed")
		}
	}
	return finding("pi-project-package", check.OK, "no project entry overrides Bushi's package", "")
}

func (a Adapter) packageDir() string {
	return filepath.Join(a.Dir, filepath.FromSlash(PackageSource))
}

// packageEntry is one packages element of a Pi settings file; filters are the keys that narrow what it loads.
type packageEntry struct {
	source  string
	filters []string
}

func packageEntries(settings string) []packageEntry {
	data, err := os.ReadFile(settings)
	if err != nil {
		return nil
	}
	var doc struct {
		Packages []any `json:"packages"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	var out []packageEntry
	for _, item := range doc.Packages {
		var e packageEntry
		switch v := item.(type) {
		case string:
			e.source = v
		case map[string]any:
			e.source, _ = v["source"].(string)
			for _, kind := range []string{"extensions", "skills", "prompts", "themes"} {
				if _, ok := v[kind]; ok {
					e.filters = append(e.filters, kind)
				}
			}
			if v["autoload"] == false {
				e.filters = append(e.filters, "autoload")
			}
		}
		if e.source != "" {
			out = append(out, e)
		}
	}
	return out
}

// bushiEntry finds the packages entry that names Bushi's package; Pi identifies a local package by its
// absolute path, relative to the settings file.
func (a Adapter) bushiEntry(settings string) (packageEntry, bool) {
	for _, e := range packageEntries(settings) {
		source := expandTilde(e.source, a.Home)
		if !filepath.IsAbs(source) {
			source = filepath.Join(filepath.Dir(settings), filepath.FromSlash(source))
		}
		if real, err := resolve(source); err == nil && (real == a.packageDir() || source == a.packageDir()) {
			return e, true
		}
	}
	return packageEntry{}, false
}

// skillCollisionFinding reports skills named like Bushi's outside its package: Pi keeps the first skill of
// a name, and a package's come last.
func (a Adapter) skillCollisionFinding() check.Finding {
	skills, err := content.Skills(content.DefaultThresholds)
	if err != nil {
		return finding("pi-skill-collision", check.Fail, err.Error(), "report this as a Bushi bug")
	}
	var found []string
	for _, dir := range a.skillDirs() {
		for _, s := range skills {
			skill := filepath.Join(dir, s.Name)
			if _, err := os.Stat(filepath.Join(skill, "SKILL.md")); err == nil && !slices.Contains(found, skill) {
				found = append(found, skill)
			}
		}
	}
	if len(found) > 0 {
		return finding("pi-skill-collision", check.Warn, "Pi loads these instead of Bushi's skills of the same name: "+strings.Join(found, ", "), "remove or rename them to use Bushi's")
	}
	return finding("pi-skill-collision", check.OK, "no other skill takes a Bushi skill's name", "")
}

// skillDirs are the directories Pi discovers skills in: the user's, the project's, and .agents/skills from
// the working directory up to the repository root.
func (a Adapter) skillDirs() []string {
	dirs := []string{filepath.Join(a.Dir, "skills")}
	if a.Home != "" {
		dirs = append(dirs, filepath.Join(a.Home, ".agents", "skills"))
	}
	if a.Cwd == "" {
		return dirs
	}
	dirs = append(dirs, filepath.Join(a.Cwd, ".pi", "skills"))
	for dir := a.Cwd; ; dir = filepath.Dir(dir) {
		dirs = append(dirs, filepath.Join(dir, ".agents", "skills"))
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil || dir == filepath.Dir(dir) {
			return dirs
		}
	}
}
