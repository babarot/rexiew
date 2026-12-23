package comment

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/babarot/rexiew/internal/flock"
)

// lock takes the lock of dir, making dir when there is none. There is one for
// all worktrees: it is held for some milliseconds, and one for each would
// leave a file for each. It is a file of its own, as the others are replaced.
func lock(ctx context.Context, dir string) (unlock func(), err error) {
	return flock.Lock(ctx, filepath.Join(dir, lockName), lockWait)
}

// ErrSending is the error of LockSend while another send has the lock.
var ErrSending = errors.New("a send runs")

// LockSend takes the lock for sending the comments of this worktree. Have it
// from before the comments are read until those that were sent are out of the
// file, so that no other rexiew sends the same ones. It does not wait: when
// another send has it, in this rexiew or in another, the error is ErrSending.
//
// It keeps no one from reading or saving comments. Each worktree has its own,
// as a send takes seconds when the other side is slow. As with the lock of the
// file, the end of a process lets go of it.
func (s *Store) LockSend() (unlock func(), err error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	path := s.path() + sendMark
	for {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return nil, err
		}
		ok, err := flock.Try(f)
		if err == nil && !ok {
			err = ErrSending
		}
		var mine, there fs.FileInfo
		if err == nil {
			mine, err = f.Stat()
		}
		if err == nil {
			there, err = os.Stat(path)
		}
		if err == nil && os.SameFile(mine, there) {
			// Removed while it is held, so that no worktree leaves one.
			return func() { _ = os.Remove(path); _ = f.Close() }, nil
		}
		_ = f.Close()
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		// The one who had it removed the file after it was opened here, and the
		// lock of a file that is gone keeps no one out.
	}
}
