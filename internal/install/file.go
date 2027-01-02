package install

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/babarot/rexiew/internal/replace"
)

// file is a file to change, as it was found.
type file struct {
	real   string // the file itself, after the links that lead to it
	text   string
	mode   fs.FileMode
	exists bool
	linked bool // the path is a link to the file
}

// open reads the file at path. One that is not there is no error, but a link
// that leads nowhere is: what it should lead to may only be missing for now.
func open(path string) (file, error) {
	f := file{real: path, mode: 0o644}
	li, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
			f.real = filepath.Join(dir, filepath.Base(path))
		}
		return f, nil
	}
	if err != nil {
		return f, reason(err)
	}
	f.exists, f.linked = true, li.Mode()&fs.ModeSymlink != 0
	if f.real, err = filepath.EvalSymlinks(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return f, errors.New("it is a link to a file that is not there")
		}
		return f, reason(err)
	}
	fi, err := os.Stat(f.real)
	if err != nil {
		return f, reason(err)
	}
	if !fi.Mode().IsRegular() { // reading a pipe could wait for ever
		return f, errors.New("it is not a regular file")
	}
	f.mode = fi.Mode().Perm()
	b, err := replace.ReadFile(f.real)
	f.text = string(b)
	return f, reason(err)
}

// maxLook is how many files and folders usedElsewhere looks at. Rex's
// settings are a handful of files, but a folder may hold anything.
const maxLook = 10_000

// usedElsewhere finds the first of the other Lua files in the directory of
// init.lua that names rexiew. Rex's settings can be split over several files,
// and require looks for them there, through links too. What cannot be read is
// passed over, as Rex could not read it either.
func usedElsewhere(p Paths) (path string, line int, found bool) {
	dirs := []string{filepath.Dir(p.Init)}
	been := map[string]bool{} // links can lead back to where they are
	for seen := 0; len(dirs) > 0 && seen < maxLook; dirs = dirs[1:] {
		real, err := filepath.EvalSymlinks(dirs[0])
		if err != nil || been[real] {
			continue
		}
		been[real] = true
		entries, _ := os.ReadDir(dirs[0])
		for _, e := range entries {
			seen++
			at := filepath.Join(dirs[0], e.Name())
			if at == p.Init || at == p.Module || e.Name() == ".git" {
				continue
			}
			if fi, err := os.Stat(at); err == nil && fi.IsDir() {
				dirs = append(dirs, at)
			} else if filepath.Ext(at) == ".lua" {
				if line, found := names(at); found {
					return at, line, true
				}
			}
		}
	}
	return "", 0, false
}

// names finds the line of a Lua file that names rexiew outside a comment.
func names(path string) (line int, found bool) {
	f, err := open(path)
	at := strings.Index(f.text, "rexiew")
	if err != nil || at < 0 {
		return 0, false
	}
	src, err := readLua(f.text)
	if err != nil { // not understood, so any mention counts
		return 1 + strings.Count(f.text[:at], "\n"), true
	}
	for _, i := range slices.Concat(src.loads, src.names) {
		return src.line(i), true
	}
	return 0, false
}

// write replaces the file whole, by a temporary one beside it, so that no
// failure leaves half of it. A link that leads to the file stays a link.
func (f file) write(s string) error {
	dir := filepath.Dir(f.real)
	if f.exists {
		if err := f.writable(); err != nil {
			return err
		}
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		return in(dir, err)
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(f.real)+"-*")
	if err != nil {
		return in(dir, err)
	}
	_, err = tmp.WriteString(s)
	if err == nil {
		err = tmp.Chmod(f.mode)
	}
	if err == nil {
		err = tmp.Sync() // before the rename, or a crash could leave it empty
	}
	err = errors.Join(err, tmp.Close())
	if err == nil {
		err = replace.Rename(tmp.Name(), f.real)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return reason(err)
}

func (f file) remove() error {
	if err := f.writable(); err != nil {
		return err
	}
	return reason(replace.Remove(f.real))
}

// writable tells why the file may not be written. Neither a rename nor a
// removal asks: they need only the directory.
func (f file) writable() error {
	w, err := os.OpenFile(f.real, os.O_WRONLY, 0)
	if err != nil {
		return reason(err)
	}
	return w.Close()
}

// in is err about the directory of a file.
func in(dir string, err error) error { return fmt.Errorf("its directory %s: %w", dir, reason(err)) }

// reason is err without the path, which the message has anyway.
func reason(err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		return pe.Err
	}
	return err
}
