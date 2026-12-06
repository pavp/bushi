package install

import (
	"os"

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
		if e.Kind != manifest.KindJSONElement || !content.IsBushiHookCommand(e.Match) {
			continue
		}
		bin := content.HookBinary(e.Match)
		theirs, err := os.Stat(bin)
		if err != nil {
			return ""
		}
		if mine, err := os.Stat(self); err == nil && os.SameFile(theirs, mine) {
			return ""
		}
		return bin
	}
	return ""
}
