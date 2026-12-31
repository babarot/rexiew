package flock

import (
	"errors"
	"io/fs"
	"testing"
	"time"
)

// Who saves the settings goes on without a lock when the error is this one.
func TestLockDir(t *testing.T) {
	_, err := LockDir(t.Context(), t.TempDir(), time.Second)
	if _, ok := errors.AsType[*fs.PathError](err); !ok {
		t.Errorf("got %v, want an *fs.PathError", err)
	}
}
