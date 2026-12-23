package git

import (
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Listing is the files of the working tree, whether or not they changed.
type Listing struct {
	// Paths are relative to the root, each once and sorted. A repository inside
	// this one is one of them, by its folder.
	Paths []string
	// Left is how many there are besides Paths, which has a limit.
	Left int
	// Ignored are the files and folders that git ignores, sorted. The path of a
	// folder ends with a slash, and what is in it is not among them: there can be
	// very much of that.
	Ignored []string
}

// Listing asks git which files there are now: the tracked ones and the others,
// but for those that were deleted, or that a sparse checkout leaves out. Of the
// ignored ones it tells apart from these, and of at most as many.
func (r *Repo) Listing(ctx context.Context, most int) (Listing, error) {
	var ignored []string
	var failed error
	var wg sync.WaitGroup
	wg.Go(func() { ignored, failed = r.ignored(ctx) })
	// Each comes with a letter for what it is, and one that was deleted a
	// second time with that letter.
	out, err := r.lsFiles(ctx, "-t", "--cached", "--others", "--deleted", "--exclude-standard")
	wg.Wait()
	if err = cmp.Or(err, failed); err != nil {
		return Listing{}, err
	}
	paths, gone := make([]string, 0, len(out)), map[string]bool{}
	for _, l := range out {
		letter, path, ok := strings.Cut(l, " ")
		switch path = strings.TrimSuffix(path, "/"); {
		case !ok || letter == "S":
		case letter == "R":
			gone[path] = true
		default:
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	paths = slices.Compact(paths) // one in conflict is there up to three times
	if len(gone) > 0 {
		paths = slices.DeleteFunc(paths, func(p string) bool { return gone[p] })
	}
	left := max(len(paths)-most, 0)
	return Listing{slices.Clip(paths[:len(paths)-left]), left, ignored[:min(len(ignored), most)]}, nil
}

func (r *Repo) ignored(ctx context.Context) ([]string, error) {
	out, err := r.lsFiles(ctx, "--others", "--ignored", "--exclude-standard", "--directory")
	if err != nil {
		return nil, err
	}
	slices.Sort(out)
	var paths []string
	for i, p := range out {
		// A folder that is not ignored, though all that is in it is, comes
		// before that.
		if strings.HasSuffix(p, "/") && i+1 < len(out) && strings.HasPrefix(out[i+1], p) {
			continue
		}
		paths = append(paths, p)
	}
	return slices.Compact(paths), nil
}

// MaxInFolder is how much InFolder tells of.
const MaxInFolder = 2000

// Inside is what is in a folder.
type Inside struct {
	// Paths are relative to the root and sorted, with a slash after that of a
	// folder. A link is not one, wherever it leads.
	Paths []string
	// More tells that there is more than Paths has.
	More bool
}

// InFolder tells what is right in the folder at path, relative to the root,
// without asking git. A link is not followed, which is an error then. That of a
// folder that is gone is fs.ErrNotExist.
func (r *Repo) InFolder(path string) (Inside, error) {
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return Inside{}, err
	}
	defer func() { _ = root.Close() }()
	path = strings.TrimSuffix(path, "/")
	for dir := path; dir != "."; dir = filepath.Dir(dir) {
		if fi, err := root.Lstat(dir); err != nil {
			return Inside{}, err
		} else if !fi.IsDir() {
			return Inside{}, &fs.PathError{Op: "read", Path: dir, Err: errors.New("it is not a folder")}
		}
	}
	f, err := root.Open(path)
	if err != nil {
		return Inside{}, err
	}
	defer func() { _ = f.Close() }()
	entries, err := f.ReadDir(MaxInFolder + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return Inside{}, err
	}
	out := Inside{More: len(entries) > MaxInFolder}
	for _, e := range entries[:min(len(entries), MaxInFolder)] {
		p := path + "/" + e.Name()
		switch {
		case e.Name() == ".git":
			continue
		case e.IsDir():
			p += "/"
		}
		out.Paths = append(out.Paths, p)
	}
	slices.Sort(out.Paths)
	return out, nil
}

// Kind is what is at a path of the working tree.
type Kind uint8

// The kinds. Only a Regular one has text to read.
const (
	Regular    Kind = iota
	Link            // it is not followed: git has only where it leads
	Repository      // one of its own, as a submodule is
	Folder
	Special // a pipe, a socket or a device
)

// KindOf tells what is at path, relative to the root, and for a Link where it
// leads. The error is fs.ErrNotExist when there is nothing.
func (r *Repo) KindOf(path string) (k Kind, to string, err error) {
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return Regular, "", err
	}
	defer func() { _ = root.Close() }()
	fi, err := root.Lstat(path)
	if err != nil {
		// A folder of it can be a file by now, which the system tells in its own
		// way.
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			if fi, err := root.Lstat(dir); err == nil && !fi.IsDir() {
				return Regular, "", fs.ErrNotExist
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
		return Regular, "", err
	}
	switch m := fi.Mode(); {
	case m.IsRegular():
		return Regular, "", nil
	case m&fs.ModeSymlink != 0:
		to, err = root.Readlink(path)
		return Link, to, err
	case !m.IsDir():
		return Special, "", nil
	}
	if _, err := root.Lstat(path + "/.git"); err == nil {
		return Repository, "", nil
	}
	return Folder, "", nil
}
