package opencode

import (
	"os"
	"path/filepath"
)

// EngramPluginFile takes Engram's plugin from a setup that works on a scratch directory: on the real one it would also
// register its server in the user's opencode.json and add another project's sidebar to tui.json, and it does not know
// OPENCODE_CONFIG_DIR. Its data directory is a scratch one too, since setup keeps a setting there.
func (a Adapter) EngramPluginFile(engramPath, scratch string) (target string, setup []string, copied string) {
	return filepath.Join(a.Dir, "plugins", "engram.ts"),
		[]string{"env", "XDG_CONFIG_HOME=" + scratch, "ENGRAM_DATA_DIR=" + filepath.Join(scratch, "data"), engramPath, "setup", RuntimeID},
		filepath.Join(scratch, "opencode", "plugins", "engram.ts")
}

// EngramServerFile is the config the scratch setup writes. Bushi's plugin registers the server from it at run time,
// which leaves the user's own config alone.
func (a Adapter) EngramServerFile(scratch string) (target, copied string) {
	return filepath.Join(a.Dir, "bushi", "engram-server.json"), filepath.Join(scratch, "opencode", "opencode.json")
}

// EngramPlugin has no version to give: the plugin file does not name one.
func (a Adapter) EngramPlugin() (string, bool) {
	target, _, _ := a.EngramPluginFile("", "")
	_, err := os.Stat(target)
	return "", err == nil
}
