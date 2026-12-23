package git

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/babarot/rexiew/internal/run"
)

// keepDir is the folder for what has to be remembered for one worktree, in the
// folder git has for that worktree, with which it goes. They are plain files. A
// ref would have git keep an object alive, but not one of a single worktree:
// maintenance run in another worktree does not see it, removes the object, and
// leaves this one with a ref that makes git fail. A ref is also pushed by a
// mirror.
const keepDir = "rexiew"

// kept is the line that keep wrote, and empty when there is none. It can be
// anything, since others can write there too.
func (r *Repo) kept(ctx context.Context, name string) (string, error) {
	dir, err := r.keepRoot(ctx)
	if errors.Is(err, errNotKept) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = dir.Close() }()
	if fi, err := dir.Lstat(name); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	} else if !fi.Mode().IsRegular() {
		return "", errNotRegular
	}
	f, err := dir.OpenFile(name, os.O_RDONLY|run.NonBlock, 0)
	if err != nil {
		return "", err
	}
	return readRegular(f)
}

// keep writes a line for the next time. The file is replaced whole, so nobody
// reads half of it.
func (r *Repo) keep(ctx context.Context, name, line string) error {
	dir, err := r.keepRoot(ctx)
	if errors.Is(err, errNotKept) {
		if err = r.makeKeepDir(); err == nil {
			dir, err = r.keepRoot(ctx)
		}
	}
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	tmp := "." + name + "-" + rand.Text()
	f, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.WriteString(line + "\n")
	err = errors.Join(werr, f.Close())
	if err == nil {
		err = dir.Rename(tmp, name)
	}
	if err != nil {
		_ = dir.Remove(tmp)
	}
	return err
}

// errNotKept is that there is no folder yet, as nothing was kept.
var errNotKept = errors.New("nothing is kept")

// keepRoot opens keepDir. A link is not followed, neither one in place of the
// folder nor one in it: it could lead to a file of someone else, which would be
// shown as what was kept, or written over.
func (r *Repo) keepRoot(ctx context.Context) (*os.Root, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	git, err := os.OpenRoot(r.gitDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = git.Close() }()
	if fi, err := git.Lstat(keepDir); errors.Is(err, fs.ErrNotExist) {
		return nil, errNotKept
	} else if err != nil {
		return nil, err
	} else if !fi.IsDir() {
		return nil, fmt.Errorf("%s in the folder of git is not a folder", keepDir)
	}
	return git.OpenRoot(keepDir)
}

// makeKeepDir makes keepDir. The folder above is that of git, and where there
// is none, none is made.
func (r *Repo) makeKeepDir() error {
	git, err := os.OpenRoot(r.gitDir)
	if err != nil {
		return err
	}
	defer func() { _ = git.Close() }()
	if err := git.Mkdir(keepDir, 0o750); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}
