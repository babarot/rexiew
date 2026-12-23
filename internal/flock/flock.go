// Package flock takes the lock of a file, for what several rexiew must not do
// at the same moment.
//
// The system lets go of a lock when the process that has it ends, however that
// happens. A lock that is a file made by its owner stays after a crash.
package flock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Lock takes the lock of the file at path, making the file and its folder when
// they are not there. It is an error when another has it for longer than wait.
// The file is to be one of its own: one that is replaced by renaming takes its
// lock with it.
func Lock(ctx context.Context, path string, wait time.Duration) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	return take(ctx, f, wait)
}

// LockDir is Lock for a folder that is there, by the lock of the folder itself.
// It is for files that are the user's own: a file for the lock would show up
// among them. Some file systems have no such lock, and the error is an
// *fs.PathError then.
func LockDir(ctx context.Context, dir string, wait time.Duration) (unlock func(), err error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	return take(ctx, f, wait)
}

// take waits for the lock of f, and closes f without it.
func take(ctx context.Context, f *os.File, wait time.Duration) (unlock func(), err error) {
	ctx, cancel := context.WithTimeoutCause(ctx, wait, fmt.Errorf("%s: another rexiew has held it for %v", f.Name(), wait))
	defer cancel()
	for pause := time.Millisecond; ; pause = min(2*pause, 50*time.Millisecond) {
		// Asked again and again, as a call that waits cannot be stopped.
		ok, err := Try(f)
		if ok {
			return func() { _ = f.Close() }, nil // which lets go of it
		}
		if err != nil {
			_ = f.Close()
			return nil, err
		}
		t := time.NewTimer(pause)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			_ = f.Close()
			return nil, context.Cause(ctx)
		}
	}
}

// Try takes the lock of f unless someone has it, and tells whether it did.
// Closing f lets go of it.
func Try(f *os.File) (bool, error) {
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
