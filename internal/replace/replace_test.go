package replace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func put(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReplace(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	put(t, a, "old")
	put(t, b, "new")
	was, err := Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := Rename(b, a); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadFile(a); string(got) != "new" || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
	// Looked at only now, the one from before is still the one from before.
	now, err := Stat(a)
	if err != nil || os.SameFile(was, now) {
		t.Errorf("the file counts as the one it replaced, %v", err)
	}
	if err := Remove(a); err != nil {
		t.Error(err)
	}
	begun := time.Now()
	_, rerr := ReadFile(a)
	_, serr := Stat(a)
	for _, err := range []error{rerr, serr, Remove(a), Rename(b, a)} {
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("no file gives %v", err)
		}
	}
	if d := time.Since(begun); d > patience/2 {
		t.Errorf("no file took %v", d)
	}
}
