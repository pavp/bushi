package claude

import (
	"fmt"
	"path/filepath"

	"github.com/pavp/bushi/internal/check"
)

// spellingFinding warns when CLAUDE_CONFIG_DIR is spelled in a way that changes the login key: on macOS
// Claude Code keys its Keychain entry by the raw variable, and an explicit default gets its own entry.
func spellingFinding(raw, home string) check.Finding {
	f := check.Finding{ID: "config-dir-spelling", Level: check.OK, Consumers: []check.Consumer{check.Doctor}}
	const why = "Claude Code keys its login by the exact spelling of CLAUDE_CONFIG_DIR, so another spelling of the same directory looks logged out"
	clean := filepath.Clean(raw)
	switch {
	case raw == "":
		f.Message = "CLAUDE_CONFIG_DIR is unset (default directory)"
	case !filepath.IsAbs(raw):
		f.Level, f.Message = check.Warn, fmt.Sprintf("CLAUDE_CONFIG_DIR=%s is relative; %s", raw, why)
		f.Remedy = "set it to an absolute path and use that one spelling everywhere; changing it means logging in again"
	case home != "" && clean == filepath.Join(home, ".claude"):
		f.Level, f.Message = check.Warn, fmt.Sprintf("CLAUDE_CONFIG_DIR=%s names the default directory explicitly; %s", raw, why)
		f.Remedy = "unset CLAUDE_CONFIG_DIR everywhere; changing it means logging in again"
	case raw != clean:
		f.Level, f.Message = check.Warn, fmt.Sprintf("CLAUDE_CONFIG_DIR=%s is not in its clean form; %s", raw, why)
		f.Remedy = fmt.Sprintf("use CLAUDE_CONFIG_DIR=%s everywhere; changing it means logging in again", clean)
	default:
		f.Message = fmt.Sprintf("CLAUDE_CONFIG_DIR=%s is spelled in its clean form", raw)
	}
	return f
}
