package config

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/tui/keymap"
)

const (
	// lookEvery is the time between two looks at the file.
	lookEvery = time.Second
	// settle is how long the file has to stay the same before it is taken, as
	// an editor may be writing it.
	settle = 100 * time.Millisecond
)

// Follower reads the config file again when it changed, and saves to it. It
// keeps nothing open and needs no closing. Its methods can be called at the same
// time, but for Next, of which one can wait.
//
// It reads the file at every look and compares what is in it. The file is
// small, and so nothing about how it was changed matters: written in place,
// replaced by another, or a link that now leads elsewhere, also when the times
// and sizes are the same, as those of files from the Nix store are.
type Follower struct {
	path string

	mu       sync.Mutex // held while the file is looked at or saved
	last     version
	good     Settings
	readings int
}

// version is what one look at the file found.
type version struct {
	src []byte
	err string // why it could not be read, or empty
	// missing is set for no file at all, which is no mistake.
	missing bool
}

func (v version) same(w version) bool {
	return bytes.Equal(v.src, w.src) && v.err == w.err && v.missing == w.missing
}

// Follow reads the config file at path as Load does, and follows it from there.
func Follow(path string) (*Follower, File) {
	f := &Follower{path: path}
	v, file := f.look()
	return f, f.take(v, file)
}

// take has v be the file as it is known, and file what is told of it.
func (f *Follower) take(v version, file File) File {
	if f.readings > 0 {
		f.keep(&file)
	}
	f.readings++
	file.Reading = f.readings
	f.last, f.good = v, file.Settings
	return file
}

// Settings are those that were told last.
func (f *Follower) Settings() Settings {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.good
}

// Save is the function Save for the file that is followed. It gives the file as
// it is with the changes, which Next does not tell of again.
func (f *Follower) Save(ctx context.Context, changes []Change) (File, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	src, err := saved(ctx, f.path, changes)
	if err != nil {
		return File{}, err
	}
	return f.take(version{src: src}, loaded(src, nil)), nil
}

// Read reads the file now, without the wait that Next has for one that may be
// half written. It is for when its editor has ended. Next does not tell of it
// again.
func (f *Follower) Read() File {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.take(f.look())
}

func (f *Follower) look() (version, File) {
	src, err := read(f.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return version{missing: true}, loaded(nil, err)
	case err != nil:
		return version{err: err.Error()}, loaded(nil, err)
	}
	return version{src: src}, loaded(src, nil)
}

// Next waits until the file is not as it was when the last call returned, and
// reads it. A setting with a mistake stays as it was before, since it may be
// half written; the others are those of the file. When nothing can be read of
// it, all of them stay. The Problems are those of the file as it is now. The
// error is for the end of ctx only, and is its cause.
func (f *Follower) Next(ctx context.Context) (File, error) {
	f.mu.Lock()
	seen, wait := f.last, lookEvery
	f.mu.Unlock()
	for {
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return File{}, context.Cause(ctx)
		}
		file, changed := f.lookAgain(&seen)
		switch {
		case file != nil:
			return *file, nil
		case !changed:
			wait = lookEvery
		case len(seen.src) == 0:
			// Many ways to write a file begin with none or an empty one, and
			// taking that would put every setting back for a moment.
			wait = lookEvery
		default:
			wait = settle
		}
	}
}

// lookAgain looks at the file once more, and gives it when it is not as it was
// told last and still as in seen, which is the look before.
func (f *Follower) lookAgain(seen *version) (file *File, changed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now, read := f.look()
	settled := now.same(*seen)
	*seen = now
	switch {
	case now.same(f.last):
		return nil, false
	case !settled:
		return nil, true
	}
	read = f.take(now, read)
	return &read, true
}

// keep puts the settings from before in place of those with a mistake. One that
// had it from the start is at its default there too.
func (f *Follower) keep(file *File) {
	wrong := func(name string) bool {
		return slices.ContainsFunc(file.Problems, func(p Problem) bool {
			return !p.Warning && (p.Setting == "" || p.Setting == name || strings.HasPrefix(name, p.Setting+"."))
		})
	}
	if wrong("") { // the whole file
		file.Settings = f.good
		for i := range file.Problems {
			p := &file.Problems[i]
			p.Reason = strings.Replace(p.Reason, useDefaults, useLast, 1)
		}
		return
	}
	for _, d := range All() {
		if v := d.Get(f.good); wrong(d.Name) && v != d.Get(file.Settings) {
			_ = d.Set(&file.Settings, v) // it was right before
		}
	}
	var bindings []keymap.Binding
	kept := false
	for _, d := range keymap.Defs() {
		from := file.Settings.Keys
		if wrong(d.Name()) {
			from, kept = f.good.Keys, true
		}
		if from.Changed(d.Action) {
			bindings = append(bindings, keymap.Binding{Table: d.Table, Name: string(d.Action), Keys: from.Bound(d.Action)})
		}
	}
	if !kept {
		return
	}
	// A key from before may be another action's in the file now. That one has
	// it then, and those with a mistake are at their defaults as at the start.
	if m, problems := keymap.Bind(bindings); len(problems) == 0 {
		file.Settings.Keys = m
	}
}
