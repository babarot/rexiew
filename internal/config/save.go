package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/flock"

	"github.com/babarot/rexiew/internal/replace"
)

const (
	// lockWait is how long another rexiew gets to end its own save.
	lockWait = 5 * time.Second
	// tries is how often a save begins again since the file changed under it.
	tries = 5
	// emptyWait is how long a file that is there but empty gets to be written.
	emptyWait = 500 * time.Millisecond
	// temporary ends the names of the files that Save makes, and abandoned is
	// how old one is that a save did not live to remove.
	temporary = ".rexiew-tmp"
	abandoned = 10 * time.Minute
	// nixStore is the store of every Nix, all of it read only.
	nixStore = "/nix/store/"
)

// Unwritable is the error of Save for a file that cannot be written. Fragment
// has what to put in by hand, or into what makes the file.
type Unwritable struct {
	// Path is the file itself, after the links that lead to it.
	Path string
	// Err says why, in words that go after "cannot be written:".
	Err error
}

func (e *Unwritable) Error() string { return "it cannot be written: " + e.Err.Error() }

func (e *Unwritable) Unwrap() error { return e.Err }

// ErrNix is why a file is Unwritable that Nix put there.
var ErrNix = errors.New("it is in the Nix store")

// Save makes the changes in the config file at path, or makes a file with them
// when there is none. Every other line stays, comments and what rexiew does not
// know too. A setting that the file does not have and that gets its default is
// not added.
//
// The file is read here, so that what someone else saved meanwhile stays: only
// the settings of the changes are written over. A link stays a link, and the
// file that it leads to is written.
//
// On an error nothing was changed, and its text says what about the file is in
// the way, without the path.
func Save(ctx context.Context, path string, changes []Change) error {
	_, err := saved(ctx, path, changes)
	return err
}

// saved is Save, and gives what is in the file then.
func saved(ctx context.Context, path string, changes []Change) ([]byte, error) {
	for range tries {
		now, done, err := save(ctx, path, changes, nil)
		if done || err != nil {
			return now, err
		}
	}
	return nil, errors.New("something else keeps changing it; nothing was saved")
}

// save is one try. It is not done when the file changed before the new one
// could take its place. A test does something in that moment with last.
func save(ctx context.Context, path string, changes []Change, last func()) (now []byte, done bool, err error) {
	real, err := resolve(path)
	if err != nil {
		return nil, false, err
	}
	src, exists, err := contents(real)
	if err == nil && len(src) == 0 {
		src, exists, err = written(ctx, real)
	}
	if err != nil {
		return nil, false, err
	}
	empty := len(src) == 0
	if out, err := edit(src, changes); err != nil || bytes.Equal(out, src) {
		return src, true, err
	}
	if err := writable(real, exists); err != nil {
		return nil, false, &Unwritable{real, err}
	}
	unlock, err := lock(ctx, filepath.Dir(real))
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	clean(real)

	// Another rexiew may have had the lock, so it is read once more.
	src, exists, err = contents(real)
	if err == nil && len(src) == 0 && !empty {
		src, exists, err = written(ctx, real)
	}
	if err != nil {
		return nil, false, err
	}
	out, err := edit(src, changes)
	if err != nil || bytes.Equal(out, src) {
		return src, true, err
	}
	if len(out) > maxBytes {
		return nil, false, errors.New("it would be too large")
	}
	// An editor takes no lock. This leaves it the moment between the look and
	// the rename, which no program can close for another.
	unchanged := func() bool {
		if last != nil {
			last()
		}
		now, there, err := contents(real)
		to, rerr := resolve(path)
		return err == nil && rerr == nil && to == real && there == exists && bytes.Equal(now, src)
	}
	switch err := writeWhole(real, out, unchanged); {
	case errors.Is(err, errChanged):
		return nil, false, nil
	case err != nil:
		return nil, false, &Unwritable{real, err}
	}
	return out, true, nil
}

// resolve is the file that path leads to, which need not be there. A link that
// leads nowhere is an error: what it should lead to may only be missing for
// now, as on a disk that is not mounted.
func resolve(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err == nil {
		return real, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", reason(err)
	}
	if _, err := os.Lstat(path); err == nil {
		return "", errDangling
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		return filepath.Join(dir, filepath.Base(path)), nil
	}
	return path, nil
}

// contents is what is in the file at path, or what a new one begins with.
func contents(path string) (src []byte, exists bool, err error) {
	src, err = read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []byte(NewFile), false, nil
	}
	return src, true, err
}

// writable tells why the file at real may not be written, and makes the
// directory of one that is not there. A rename does not ask the file: it needs
// only the directory.
func writable(real string, exists bool) error {
	if strings.HasPrefix(real, nixStore) {
		return ErrNix
	}
	if !exists {
		return reason(os.MkdirAll(filepath.Dir(real), 0o755))
	}
	f, err := os.OpenFile(real, os.O_WRONLY, 0)
	if err != nil {
		return reason(err)
	}
	return f.Close()
}

var errChanged = errors.New("it changed")

// written is the contents of a file that was found empty, once there is
// something in it. An editor that writes a file in place empties it first, and
// what it had would be lost if that were taken for all of it. A file that stays
// empty is one.
func written(ctx context.Context, path string) (src []byte, exists bool, err error) {
	const pause = 20 * time.Millisecond
	for waited := time.Duration(0); ; waited += pause {
		src, exists, err = contents(path)
		if err != nil || len(src) > 0 || waited >= emptyWait {
			return src, exists, err
		}
		t := time.NewTimer(pause)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return nil, false, context.Cause(ctx)
		}
	}
}

// writeWhole writes a file, by a temporary one beside it, so that no failure
// leaves half of it. The mode of the file stays, and a new one has that which
// the umask gives. ok is asked at the last moment.
func writeWhole(path string, b []byte, ok func() bool) error {
	mode := fs.FileMode(0o644)
	fi, err := os.Stat(path)
	if err == nil {
		mode = fi.Mode().Perm()
	}
	name := filepath.Join(filepath.Dir(path), fmt.Sprintf(".%s-%d%s", filepath.Base(path), rand.Uint64(), temporary))
	tmp, terr := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if terr != nil {
		return fmt.Errorf("its directory: %w", reason(terr))
	}
	defer func() { _ = os.Remove(name) }() // does nothing after the rename
	_, werr := tmp.Write(b)
	if werr == nil && err == nil {
		werr = tmp.Chmod(mode)
	}
	if werr == nil {
		werr = tmp.Sync() // before the rename, or a crash could leave it empty
	}
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return reason(err)
	}
	if !ok() {
		return errChanged
	}
	return reason(replace.Rename(name, path))
}

// clean removes the temporary files of saves of path that were killed. It is
// for the one who has the lock, but where there are no locks another may be
// writing one, so only old ones go. Those that cannot go do no harm.
func clean(path string) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return
	}
	for _, e := range entries {
		n, ok := strings.CutPrefix(e.Name(), "."+filepath.Base(path)+"-")
		n, ours := strings.CutSuffix(n, temporary)
		if _, err := strconv.ParseUint(n, 10, 64); !ok || !ours || err != nil {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() && time.Since(fi.ModTime()) > abandoned {
			_ = os.Remove(filepath.Join(filepath.Dir(path), e.Name()))
		}
	}
}

// lock keeps any other rexiew from saving to dir.
func lock(ctx context.Context, dir string) (unlock func(), err error) {
	unlock, err = flock.LockDir(ctx, dir, lockWait)
	switch _, none := errors.AsType[*fs.PathError](err); {
	case err == nil:
		return unlock, nil
	case none:
		// Some file systems have no locks. The look before the rename still
		// finds nearly every other writer there.
		return func() {}, nil
	case ctx.Err() != nil:
		return nil, context.Cause(ctx)
	}
	return nil, fmt.Errorf("another rexiew has been saving it for %v", lockWait)
}

// Fragment is the changes as lines of a config file, to add by hand where Save
// cannot. A setting that goes back to its default is there with that.
func Fragment(changes []Change) string {
	var b strings.Builder
	for _, t := range Tables() {
		var lines []string
		for _, d := range settingsOf(t.Name) {
			for _, c := range changes {
				if c.Name != d.Name {
					continue
				}
				_, key := d.split()
				switch {
				case c.Value != nil:
					lines = append(lines, key+" = "+literal(c.Value))
				case d.Optional:
					lines = append(lines, "# without "+key)
				default:
					lines = append(lines, key+" = "+literal(d.Get(Default())))
				}
			}
		}
		writeTable(&b, t.Name, "", lines)
	}
	return b.String()
}

// Editable tells why the config file at path cannot be changed in an editor, as
// an *Unwritable when that is about writing it. One that is not there can be when
// it can be made.
func Editable(path string) error {
	real, err := resolve(path)
	if err != nil {
		return err
	}
	_, err = os.Stat(real)
	if err := writable(real, !errors.Is(err, fs.ErrNotExist)); err != nil {
		return &Unwritable{real, err}
	}
	return nil
}

// Init writes a config file without settings at path, unless something is
// there already. wrote tells which.
func Init(path string) (wrote bool, err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, reason(err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, reason(err)
	}
	_, err = f.WriteString(NewFile)
	return true, reason(errors.Join(err, f.Close()))
}
