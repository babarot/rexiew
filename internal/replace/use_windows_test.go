package replace

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// hold opens a file as a program does that shares it with nobody, or only with those
// that read and write.
func hold(t *testing.T, path string, share uint32) (let func()) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return func() { _ = windows.CloseHandle(h) }
}

// TestInUse has another program have the file open, for a moment and for long.
func TestInUse(t *testing.T) {
	for name, share := range map[string]uint32{"nobody": 0, "readers": windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE} {
		for what, do := range map[string]func(a, b string) error{
			"rename": func(a, b string) error { return Rename(b, a) },
			"remove": func(a, _ string) error { return Remove(a) },
			"read":   func(a, _ string) error { _, err := ReadFile(a); return err },
		} {
			if what == "read" && share != 0 {
				continue
			}
			t.Run(what+" shared with "+name, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
				put(t, a, "old")
				put(t, b, "new")
				let := hold(t, a, share)
				begun := time.Now()
				if err := do(a, b); err == nil || !inUse(err) {
					t.Errorf("held for long it gives %v", err)
				}
				if d := time.Since(begun); d < patience || d > 3*patience {
					t.Errorf("it gave up after %v", d)
				}
				time.AfterFunc(100*time.Millisecond, let)
				if err := do(a, b); err != nil {
					t.Errorf("held for a moment it gives %v", err)
				}
			})
		}
	}
}

// TestInUseKeeps leaves both files when one cannot be replaced.
func TestInUseKeeps(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	put(t, a, "old")
	put(t, b, "new")
	let := hold(t, a, windows.FILE_SHARE_READ)
	defer let()
	if err := Rename(b, a); err == nil {
		t.Error("it was replaced")
	}
	for path, want := range map[string]string{a: "old", b: "new"} {
		if got, err := os.ReadFile(path); string(got) != want || err != nil {
			t.Errorf("%s has %q, %v", path, got, err)
		}
	}
}

// TestReplaceWhileRead replaces a file that is open all the time by those who let
// it be removed. They go on with the old one.
func TestReplaceWhileRead(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a 日本"), filepath.Join(dir, "b")
	put(t, a, "old")
	put(t, b, "new")
	let := hold(t, a, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE)
	defer let()
	begun := time.Now()
	if err := Rename(b, a); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(begun); d > patience/2 {
		t.Errorf("it took %v", d)
	}
	if got, err := ReadFile(a); string(got) != "new" || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
}
