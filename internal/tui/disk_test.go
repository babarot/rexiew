package tui

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/lastturn"
	"github.com/babarot/rexiew/internal/turn"
)

// disk is every file of the working tree, for the Files tab, and the fake of the
// real one: it tells after every write.
type disk struct {
	mu     sync.Mutex
	files  map[string]string
	kinds  map[string]changes.Entry // those with no text
	fail   error
	broken map[string]error // the files that cannot be read
	left   int
	// ignored are the ignored files and folders, and in what is in a folder.
	ignored []string
	in      map[string]git.Inside
	hide    func(path string) bool // has files not be listed
	skip    func(path, text string) git.Skip
	wait    func() time.Duration
	last    *git.Listing

	poked        chan struct{} // holds one when there is something new
	lists, reads int
}

func newDisk(wait func() time.Duration) *disk {
	d := &disk{files: map[string]string{}, wait: wait, poked: make(chan struct{}, 1)}
	d.Refresh()
	return d
}

func (d *disk) set(change func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	change()
	d.Refresh()
}

func (d *disk) Refresh() {
	select {
	case d.poked <- struct{}{}:
	default:
	}
}

func (d *disk) Next(ctx context.Context) (changes.AllUpdate, error) {
	select {
	case <-d.poked:
	case <-ctx.Done():
		return changes.AllUpdate{}, context.Cause(ctx)
	}
	select {
	case <-time.After(d.wait()):
	case <-ctx.Done():
		d.Refresh()
		return changes.AllUpdate{}, context.Cause(ctx)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lists++
	if d.fail != nil {
		return changes.AllUpdate{Files: d.last, Err: d.fail}, nil
	}
	paths := slices.Concat(slices.Collect(maps.Keys(d.files)), slices.Collect(maps.Keys(d.kinds)))
	slices.Sort(paths)
	if d.hide != nil {
		paths = slices.DeleteFunc(paths, d.hide)
	}
	if d.last == nil || d.last.Left != d.left || !slices.Equal(d.last.Paths, paths) || !slices.Equal(d.last.Ignored, d.ignored) {
		d.last = &git.Listing{Paths: paths, Left: d.left, Ignored: d.ignored}
	}
	return changes.AllUpdate{Files: d.last}, nil
}

func (d *disk) InFolder(ctx context.Context, path string) (git.Inside, error) {
	time.Sleep(d.wait())
	d.mu.Lock()
	defer d.mu.Unlock()
	in, ok := d.in[path]
	if !ok {
		return in, fs.ErrNotExist
	}
	return in, context.Cause(ctx)
}

func (d *disk) Read(ctx context.Context, path string) (changes.Entry, error) {
	time.Sleep(d.wait())
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reads++
	if ctx.Err() != nil {
		return changes.Entry{}, context.Cause(ctx)
	}
	if err := d.broken[path]; err != nil {
		return changes.Entry{}, err
	}
	if e, ok := d.kinds[path]; ok {
		e.Path = path
		return e, nil
	}
	s, ok := d.files[path]
	e := changes.Entry{File: changes.File{File: git.File{Path: path}}, Gone: !ok}
	if ok {
		v := versionOf(s)
		v.Mode, v.ID = "", fmt.Sprintf("now:%x", sha256.Sum256([]byte(s)))
		e.Old, e.New = v, v
		if d.skip != nil {
			e.Skip = d.skip(path, s)
		}
	}
	return e, nil
}

// whole has the working tree be what did not change and these files.
func (w *world) whole(files ...changes.File) {
	w.tree.mu.Lock()
	all := maps.Clone(w.tree.files)
	w.tree.mu.Unlock()
	for _, f := range files {
		if f.Status == git.Deleted {
			delete(all, f.Path)
		} else {
			all[f.Path] = f.New.Text
		}
		if f.OldPath != "" {
			delete(all, f.OldPath)
		}
	}
	w.disk.set(func() { w.disk.files = all })
}

// told are the turns of the agents as a test tells of them.
type told struct{ updates chan lastturn.Update }

func (t *told) Next(ctx context.Context) (lastturn.Update, error) {
	select {
	case u := <-t.updates:
		return u, nil
	case <-ctx.Done():
		return lastturn.Update{}, context.Cause(ctx)
	}
}

// turn tells of a last turn that began with this snapshot.
func (w *world) turn(tree string, running bool) {
	w.t.Helper()
	w.tells(lastturn.Update{Last: turn.Last{Known: turn.Ready, Tree: tree, Running: running}, Here: lastturn.Somebody})
}

func (w *world) tells(u lastturn.Update) {
	w.t.Helper()
	w.turns.updates <- u
	w.settle()
}
