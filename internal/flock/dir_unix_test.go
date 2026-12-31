//go:build unix

package flock

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLockDir(t *testing.T) {
	dir := t.TempDir()
	unlock, err := LockDir(t.Context(), dir, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LockDir(t.Context(), dir, 20*time.Millisecond); err == nil {
		t.Error("it is given twice")
	}
	unlock()
	if unlock, err = LockDir(t.Context(), dir, time.Second); err != nil {
		t.Fatal(err)
	}
	unlock()
	if left, err := os.ReadDir(dir); err != nil || len(left) > 0 {
		t.Errorf("it leaves %v, %v", left, err)
	}
	if _, err := LockDir(t.Context(), filepath.Join(dir, "none"), time.Second); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("of a folder that is not there: %v", err)
	}
}
