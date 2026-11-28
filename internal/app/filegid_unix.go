//go:build unix

package app

import (
	"os"
	"strconv"
	"syscall"
)

// fileGID is the group that owns the file, "" when the system does not say.
func fileGID(st os.FileInfo) string {
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		return strconv.FormatUint(uint64(sys.Gid), 10)
	}
	return ""
}
