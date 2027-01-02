//go:build unix

package comment

import "os"

// letGo lets go of the lock of a send. The file is removed while the lock is
// held, so that no worktree leaves one.
func letGo(f *os.File) {
	_ = os.Remove(f.Name())
	_ = f.Close()
}
