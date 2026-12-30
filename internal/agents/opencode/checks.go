package opencode

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/manifest"
)

var (
	reinstall = "run " + Host.Install
	// Install leaves a file changed by hand as it is.
	reinstallChanged = reinstall + "; if you changed that file, delete it first"
)

// RuntimeChecks reports what keeps OpenCode from running Bushi as installed. OpenCode says nothing of a plugin it
// could not load, so doctor looks for each cause and for the record a started plugin leaves.
func (a Adapter) RuntimeChecks(string) []check.Finding {
	v := a.readVersion()
	return []check.Finding{versionFinding(v), a.pluginFinding(), a.binaryFinding(), a.startedFinding(v)}
}

func finding(id string, level check.Level, message, remedy string) check.Finding {
	return check.Finding{ID: id, Level: level, Consumers: []check.Consumer{check.Doctor}, Message: message, Remedy: remedy}
}

func versionFinding(v version) check.Finding {
	const id = "opencode-version"
	if v.problem != "" {
		return finding(id, check.Fail, v.problem, v.remedy)
	}
	if v.newerThanTested() {
		f := finding(id, check.Warn, fmt.Sprintf("OpenCode %s is newer than %s, the last release line Bushi was tested on, so parts of Bushi may not work", v, testedLine),
			"check that bushi doctor --runtime "+RuntimeID+" reports the plugin as started")
		f.Consumers = append(f.Consumers, check.Install)
		return f
	}
	return finding(id, check.OK, "OpenCode "+v.String(), "")
}

func (a Adapter) pluginFinding() check.Finding {
	const id = "opencode-plugin"
	for _, name := range []string{"index.js", "tui.js", "settings.json", "instructions.md"} {
		if _, err := os.Stat(filepath.Join(a.pluginDir(), name)); err != nil {
			return finding(id, check.Fail, fmt.Sprintf("Bushi's plugin is incomplete, %s is missing: %v", name, err), reinstall)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(a.pluginDir(), "index.js")); !strings.HasPrefix(string(data), plugin+readsMark) {
		return finding(id, check.Warn, filepath.Join(a.pluginDir(), "index.js")+" differs from the plugin this bushi installs", reinstallChanged)
	}
	return finding(id, check.OK, "Bushi's plugin is in "+a.pluginDir(), "")
}

// binaryFinding checks the bushi the plugin runs, since without it commands run with no guard.
func (a Adapter) binaryFinding() check.Finding {
	const id = "opencode-bushi-binary"
	bin, path, err := a.pluginBinary()
	if err == nil {
		_, err = exec.LookPath(bin)
	}
	if err != nil {
		return finding(id, check.Fail, fmt.Sprintf("OpenCode cannot run the bushi that %s names, so commands run there without Bushi's guards: %v", path, err), reinstallChanged)
	}
	return finding(id, check.OK, "OpenCode runs "+bin, "")
}

// PluginBinary is the bushi the plugin in dir runs, empty when its settings cannot be read.
func PluginBinary(dir string) string {
	bin, _, _ := Adapter{Dir: dir}.pluginBinary()
	return bin
}

func (a Adapter) pluginBinary() (bin, path string, err error) {
	path = filepath.Join(a.pluginDir(), "settings.json")
	var settings pluginSettings
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &settings)
	}
	return settings.Bin, path, err
}

// startedFinding never fails: right after an install no plugin has started yet.
func (a Adapter) startedFinding(v version) check.Finding {
	const id = "opencode-plugin-started"
	var record struct{ Plugin, OpenCode string }
	data, err := os.ReadFile(filepath.Join(a.Dir, "bushi", "plugin-started.json"))
	if err == nil {
		err = json.Unmarshal(data, &record)
	}
	if err != nil || record.Plugin != a.pluginDigest() || record.OpenCode != v.String() {
		return finding(id, check.Warn, "this version of Bushi's plugin has not started in this version of OpenCode yet",
			"open OpenCode in a project and run bushi doctor --runtime "+RuntimeID+" again; if this stays, run opencode service restart, which ends the sessions running in it; opencode --standalone --print-logs shows why the plugin does not load")
	}
	return finding(id, check.OK, "Bushi's plugin has started in OpenCode "+record.OpenCode, "")
}

func (a Adapter) pluginDir() string { return filepath.Join(a.Dir, "plugins", "bushi") }

func (a Adapter) pluginDigest() string {
	data, err := os.ReadFile(filepath.Join(a.pluginDir(), "index.js"))
	if err != nil {
		return ""
	}
	return manifest.HashBytes(data)
}
