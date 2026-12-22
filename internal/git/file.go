package git

import (
	"fmt"
	"io"
	"os"

	"github.com/babarot/rexiew/internal/run"
)

// ReadFile reads a file of the working tree as it is now. path is relative to
// the root. A link that leads out of the repository is not followed, and only
// a regular file is read: a device or a named pipe could hang or never end.
// The limits of one file apply, as in Diff; the Skip tells which one left out
// the text.
func (r *Repo) ReadFile(path string) (Content, Skip, error) {
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return Content{}, NotSkipped, err
	}
	defer func() { _ = root.Close() }()
	// Asked before it is opened, since opening a device can already do
	// something, and again after, since it can be another file by then.
	if fi, err := root.Stat(path); err != nil {
		return Content{}, NotSkipped, err
	} else if !fi.Mode().IsRegular() {
		return Content{}, NotSkipped, notRegular(path)
	}
	f, err := root.OpenFile(path, os.O_RDONLY|run.NonBlock, 0)
	if err != nil {
		return Content{}, NotSkipped, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return Content{}, NotSkipped, err
	}
	if !fi.Mode().IsRegular() {
		return Content{}, NotSkipped, notRegular(path)
	}
	c := Content{Size: fi.Size()}
	if c.Size > MaxFileBytes {
		return c, TooManyBytes, nil
	}
	// It can grow while it is read.
	b, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	if err != nil {
		return Content{}, NotSkipped, err
	}
	c.Size = int64(len(b))
	if c.Size > MaxFileBytes {
		return c, TooManyBytes, nil
	}
	c.Text = string(b)
	c.Lines = countLines(c.Text)
	if s := (&blob{Content: c, binary: isBinary(c.Text)}).skip(); s != NotSkipped {
		c.Text = ""
		return c, s, nil
	}
	return c, NotSkipped, nil
}

func notRegular(path string) error { return fmt.Errorf("%q is not a regular file", path) }
