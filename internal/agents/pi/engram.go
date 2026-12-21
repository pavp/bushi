package pi

import (
	"path/filepath"
	"strings"
)

// engramPackage is the Pi package engram setup installs, which carries Engram's tools and protocol.
const engramPackage = "npm:gentle-engram"

// EngramFloor is the only engram release whose Pi setup Bushi was tested on.
func (a Adapter) EngramFloor() string { return "3.8.0" }

// EngramSlim is false: engram's slim mode takes effect only on Claude Code.
func (a Adapter) EngramSlim() bool { return false }

func (a Adapter) EngramSetup(engramPath string) []string {
	return a.inDir(engramPath, "setup", RuntimeID)
}

func (a Adapter) EngramPluginUninstall() []string { return a.inDir("pi", "remove", engramPackage) }

// inDir names the agent directory in the command, since upgrade converges installs the environment does not name.
func (a Adapter) inDir(argv ...string) []string {
	return append([]string{"env", "PI_CODING_AGENT_DIR=" + a.Dir}, argv...)
}

// EngramPlugin finds Engram's package in settings.json.
func (a Adapter) EngramPlugin() (string, bool) { return a.installedPackage(engramPackage) }

// installedPackage finds an npm package in settings.json; an entry without a version reads as unpinned.
func (a Adapter) installedPackage(name string) (string, bool) {
	for _, e := range packageEntries(filepath.Join(a.Dir, "settings.json")) {
		if e.source == name {
			return "unpinned", true
		}
		if v, ok := strings.CutPrefix(e.source, name+"@"); ok {
			return v, true
		}
	}
	return "", false
}
