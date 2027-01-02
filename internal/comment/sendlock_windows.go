package comment

import "os"

// letGo lets go of the lock of a send. The file stays, one empty file for each
// worktree: it cannot be removed while it is open, and removed after that it
// could fail another send that is opening it, which would go on without a lock.
func letGo(f *os.File) { _ = f.Close() }
