package claude

import (
	"io/fs"
	"syscall"
	"time"
)

// changedAt is when the file's content, name or metadata last changed, which a copy or move that keeps the
// modification time still updates.
func changedAt(info fs.FileInfo) time.Time {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctimespec.Unix())
	}
	return info.ModTime()
}
