//go:build unix

package config

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func pipe(path string) error { return syscall.Mkfifo(path, 0o600) }

// A new file is as open as the umask lets it be.
func TestSaveKeepsToTheUmask(t *testing.T) {
	old := syscall.Umask(0o077) // no other test runs beside this one
	defer syscall.Umask(old)
	path := filepath.Join(t.TempDir(), FileName)
	if err := Save(t.Context(), path, toSplit); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the file is %v, %v", fi.Mode(), err)
	}
}
