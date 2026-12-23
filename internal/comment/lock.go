package comment

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// lock takes the lock of dir, making dir when there is none. There is one for
// all worktrees: it is held for some milliseconds, and one for each would
// leave a file for each. It is a file of its own, as the others are replaced.
//
// The system lets go of it when the process that has it ends, however that
// happens. A lock that is a file made by its owner stays after a crash.
func lock(ctx context.Context, dir string) (unlock func(), err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, lockName), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeoutCause(ctx, lockWait, fmt.Errorf("%s: another rexiew has held it for %v", f.Name(), lockWait))
	defer cancel()
	for wait := time.Millisecond; ; wait = min(2*wait, 50*time.Millisecond) {
		// Asked again and again, as a call that waits cannot be stopped.
		ok, err := tryLock(f)
		if ok {
			return func() { _ = f.Close() }, nil // which lets go of it
		}
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			_ = f.Close()
			return nil, context.Cause(ctx)
		}
	}
}

// tryLock takes the lock of f unless someone has it.
func tryLock(f *os.File) (bool, error) {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, syscall.EWOULDBLOCK):
			return false, nil
		case !errors.Is(err, syscall.EINTR):
			return false, &os.PathError{Op: "lock", Path: f.Name(), Err: err}
		}
	}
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
		ok, err := tryLock(f)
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
