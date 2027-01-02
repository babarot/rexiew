//go:build unix

package state

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestUnreadableFile(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads it")
	}
	dir := t.TempDir()
	path := write(t, dir, `{"list_width": 40}`)
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if err := Open(dir).SaveListWidth(20); err == nil {
		t.Error("a file that cannot be read was replaced")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Open(dir).Load(); err != nil || got.ListWidth != 40 {
		t.Errorf("the file reads as %+v, %v", got, err)
	}
}

func TestPipe(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, fileName), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Open(dir).Load(); err == nil {
		t.Errorf("a pipe reads as %+v", got)
	}
	if err := Open(dir).SaveListWidth(20); err == nil {
		t.Error("a pipe was replaced")
	}
}
