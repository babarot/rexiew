package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
)

func write(t *testing.T, dir, s string) string {
	t.Helper()
	path := filepath.Join(dir, fileName)
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSaveAndLoad(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rexiew")
	s := Open(dir)
	if got, err := s.Load(); err != nil || got != (State{}) {
		t.Errorf("before the first save: %+v, %v", got, err)
	}
	if err := s.SaveListWidth(42); err != nil {
		t.Fatal(err)
	}
	if err := Open(dir).SaveListHeight(9); err != nil { // another rexiew
		t.Fatal(err)
	}
	if got, err := s.Load(); err != nil || got != (State{ListWidth: 42, ListHeight: 9}) {
		t.Errorf("got %+v, %v", got, err)
	}
	for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, "state.json"): 0o600} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s has mode %o, want %o", path, got, want)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Errorf("left are %v, %v", files, err)
	}
}

// What a newer rexiew wrote is kept, and what it wrote in another form is not
// read.
func TestNewerContents(t *testing.T) {
	dir := t.TempDir()
	path := write(t, dir, `{"list_width": {"wide": 40}, "list_height": 7, "last": {"b": 1.50, "a": [1, 2]}, "n": 12345678901234567890}`)
	s := Open(dir)
	if got, err := s.Load(); err == nil || got != (State{ListHeight: 7}) {
		t.Errorf("got %+v, %v; want the height, and an error for the width", got, err)
	}
	if err := s.SaveListHeight(8); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(strings.Fields(string(b)), "")
	if want := `{"last":{"b":1.50,"a":[1,2]},"list_height":8,"list_width":{"wide":40},"n":12345678901234567890}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestBrokenFile(t *testing.T) {
	for _, src := range []string{"", "{\"list_width\": 4", "[1]", "null"} {
		dir := t.TempDir()
		path := write(t, dir, src)
		s := Open(dir)
		if got, err := s.Load(); err == nil || got != (State{}) {
			t.Errorf("%q reads as %+v, %v", src, got, err)
		}
		if err := s.SaveListWidth(30); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Load(); err != nil || got.ListWidth != 30 {
			t.Errorf("after %q, a save reads as %+v, %v", src, got, err)
		}
		if b, err := os.ReadFile(path + ".broken"); err != nil || string(b) != src {
			t.Errorf("%q was kept as %q, %v", src, b, err)
		}
	}
}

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

// A link, as dotfiles have, is written through.
func TestLink(t *testing.T) {
	real, dir := t.TempDir(), t.TempDir()
	target := write(t, real, "not JSON")
	link := filepath.Join(dir, fileName)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := Open(dir).SaveListWidth(33); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link became %v, %v", fi.Mode(), err)
	}
	if got, err := Open(real).Load(); err != nil || got.ListWidth != 33 {
		t.Errorf("the file reads as %+v, %v", got, err)
	}
	if b, err := os.ReadFile(target + ".broken"); err != nil || string(b) != "not JSON" {
		t.Errorf("what was there is kept as %q, %v", b, err)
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

func TestNegativeSize(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, `{"list_width": -3}`)
	if got, err := Open(dir).Load(); err != nil || got != (State{}) {
		t.Errorf("got %+v, %v", got, err)
	}
}

// Several rexiew that save at once never leave half a file, nor lose what
// none of them knows.
func TestManyWriters(t *testing.T) {
	dir := t.TempDir()
	path := write(t, dir, `{"other": true}`)
	stop := make(chan struct{})
	var readers, writers sync.WaitGroup
	readers.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			b, err := os.ReadFile(path)
			if err != nil || !json.Valid(b) {
				t.Errorf("a reader found %q, %v", b, err)
				return
			}
		}
	})
	for i := range 8 {
		s := Open(dir) // each its own, as another process has
		writers.Go(func() {
			for n := range 20 {
				if err := s.SaveListWidth(20 + i + n); err != nil {
					t.Error(err)
				}
			}
		})
	}
	writers.Wait()
	close(stop)
	readers.Wait()
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), `"other": true`) {
		t.Errorf("in the end there is %q, %v", b, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Errorf("left are %v, %v", files, err)
	}
}
