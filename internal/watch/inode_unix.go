//go:build unix

package watch

import (
	"io/fs"
	"syscall"
)

// inode is the number of the file, and 0 when it is not known.
func inode(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ino
	}
	return 0
}
