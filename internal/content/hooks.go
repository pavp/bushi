package content

import (
	"path/filepath"
	"strings"
)

// IsBushiHookCommand matches a bushi binary running "hook" whatever its path, because the binary may have moved.
func IsBushiHookCommand(s string) bool {
	fields := strings.Fields(s)
	return len(fields) >= 2 && strings.HasPrefix(filepath.Base(fields[0]), "bushi") && fields[1] == "hook"
}

// HookBinary returns the binary path of a Bushi hook command, which may contain spaces.
func HookBinary(command string) string {
	if i := strings.LastIndex(command, " hook "); i >= 0 {
		return command[:i]
	}
	return command
}
