package flock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// lockDir goes by a name, as a folder has no lock: who makes a mutex of that name
// has the lock for as long as it is open. The system closes it when the process
// ends. Nobody waits for the mutex itself, which would belong to a thread.
func lockDir(ctx context.Context, dir string, wait time.Duration) (unlock func(), err error) {
	if _, err := os.Stat(dir); err != nil {
		return nil, err
	}
	// One name for each folder, however it is written.
	full, err := filepath.EvalSymlinks(dir)
	if err == nil {
		full, err = filepath.Abs(full)
	}
	if err != nil {
		return nil, &os.PathError{Op: "lock", Path: dir, Err: err}
	}
	sum := sha256.Sum256([]byte(strings.ToLower(full)))
	name, err := windows.UTF16PtrFromString(`Global\rexiew-` + hex.EncodeToString(sum[:16]))
	if err != nil {
		return nil, &os.PathError{Op: "lock", Path: dir, Err: err}
	}
	var mutex windows.Handle
	err = until(ctx, dir, wait, func() (bool, error) {
		h, err := windows.CreateMutex(nil, false, name)
		if err == nil {
			mutex = h
			return true, nil
		}
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		// One that another user made is there, and cannot be opened.
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return false, nil
		}
		return false, &os.PathError{Op: "lock", Path: dir, Err: err}
	})
	if err != nil {
		return nil, err
	}
	return func() { _ = windows.CloseHandle(mutex) }, nil
}
