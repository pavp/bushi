package capture

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
)

// exitMark is how shells tell a terminal that a command ended and with which code; terminals never show it.
var exitMark = regexp.MustCompile(`\x1b\]133;D;(-?\d+)\x07`)

// WithExit adds a command's exit code to its saved output, out of sight.
func WithExit(out []byte, exit int) []byte {
	return slices.Concat(out, fmt.Appendf(nil, "\x1b]133;D;%d\x07", exit))
}

// SavedExit is the last exit code saved in out, nil when it holds none.
func SavedExit(out []byte) *int {
	marks := exitMark.FindAllSubmatch(out, -1)
	if len(marks) == 0 {
		return nil
	}
	exit, err := strconv.Atoi(string(marks[len(marks)-1][1]))
	if err != nil {
		return nil
	}
	return &exit
}
