package install

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
)

// ForeignHooks returns the bushi binary that configDir's recorded hooks run when it exists and is
// another file than self, so upgrading self leaves another bushi's install alone. It returns "" when
// the hooks run self, through any symlink, and when their binary is gone, so that install is adopted.
func ForeignHooks(configDir, self string) string {
	m, err := manifest.Load(configDir)
	if err != nil {
		return ""
	}
	for _, e := range m.Artifacts {
		bin := content.HookBinary(e.Match)
		// The binary path may contain spaces, so it is matched as a whole rather than as the first field.
		if e.Kind != manifest.KindJSONElement || bin == e.Match || !strings.HasPrefix(filepath.Base(bin), "bushi") {
			continue
		}
		return AnotherBinary(bin, self)
	}
	return ""
}

// AnotherBinary is bin when it exists and is another file than self, and "" otherwise.
func AnotherBinary(bin, self string) string {
	theirs, err := os.Stat(bin)
	if err != nil {
		return ""
	}
	if mine, err := os.Stat(self); err == nil && os.SameFile(theirs, mine) {
		return ""
	}
	return bin
}
