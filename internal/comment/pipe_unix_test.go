//go:build unix

package comment

import (
	"os"
	"syscall"
	"testing"
)

func TestPipe(t *testing.T) {
	st := Open(t.TempDir(), "/shop")
	if err := os.MkdirAll(st.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(st.path(), 0o600); err != nil {
		t.Fatal(err)
	}
	set := NewSet(clock())
	add(set, "cart.go", 1, "one")
	c, _ := set.Unsaved()
	if _, err := st.Load(t.Context()); err == nil {
		t.Error("a pipe was read")
	}
	if _, err := st.Save(t.Context(), c); err == nil {
		t.Error("a pipe was replaced")
	}
}
