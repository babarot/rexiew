package watch

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"slices"
	"syscall"
	"time"

	"github.com/babarot/rexiew/internal/git"
)

// ErrNotReady is the error of a question about the files before they are
// known.
var ErrNotReady = errors.New("the files have not been looked at yet")

// look is how everything was at one check.
type look struct {
	at                       time.Time // when the check began
	refs, rules, files, dirs marks
	// settled is false when the list of files may have missed one: git gave a
	// path that was not known before, and it could have changed between the
	// listing and the look at it. The next check lists them again.
	settled bool
}

// marks are paths with how each was, in the order they were given.
type marks []mark

type mark struct {
	path string
	stamp
}

func (m marks) differ(other marks) bool { return !slices.Equal(m, other) }

func (m marks) paths() []string {
	paths := make([]string, len(m))
	for i := range m {
		paths[i] = m[i].path
	}
	return paths
}

// stamp is what tells one version of a file from another without reading it.
// The zero stamp is for a file that is not there.
type stamp struct {
	size  int64
	mtime int64 // in nanoseconds
	mode  fs.FileMode
	inode uint64 // another file moved here can have the same size and time
	// head stands for the commit of a repository inside this one. A commit in
	// it changes nothing about its folder.
	head uint64
}

type statFunc func(path string, follow bool) (fs.FileInfo, error)

func statPath(path string, follow bool) (fs.FileInfo, error) {
	if follow {
		return os.Stat(path)
	}
	return os.Lstat(path)
}

func (w *Watcher) stamp(path string, follow bool) stamp {
	fi, err := w.stat(path, follow)
	if err != nil {
		return stamp{} // one that cannot be looked at is as good as gone
	}
	s := stamp{size: fi.Size(), mtime: fi.ModTime().UnixNano(), mode: fi.Mode()}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		s.inode = st.Ino
	}
	return s
}

// own is the stamp of a file of git's or of a folder. A link is followed: git
// reads what it leads to.
func (w *Watcher) own(path string) stamp { return w.stamp(path, true) }

// file is the stamp of a file of the working tree. A link is not followed: git
// takes the link itself as the content.
func (w *Watcher) file(path string) stamp {
	s := w.stamp(path, false)
	if s.mode.IsDir() {
		h := fnv.New64a()
		for _, p := range git.NestedRefFiles(path) {
			_, _ = fmt.Fprintf(h, "%q %v\n", p, w.own(p))
		}
		s.head = h.Sum64()
	}
	return s
}

// ctxEvery is how many files are looked at between two looks at the context.
const ctxEvery = 1024

func markAll(ctx context.Context, paths []string, stampOf func(string) stamp) (marks, error) {
	m := make(marks, len(paths))
	for i, p := range paths {
		if i%ctxEvery == 0 && ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		m[i] = mark{p, stampOf(p)}
	}
	return m, nil
}

// again looks at the paths of last once more. The refs are asked for anew,
// since HEAD can be on another branch.
func (w *Watcher) again(ctx context.Context, last *look) (*look, error) {
	now := &look{settled: last.settled}
	for _, g := range []struct {
		to      *marks
		paths   []string
		stampOf func(string) stamp
	}{
		{&now.refs, w.repo.RefFiles(w.revs...), w.own},
		{&now.rules, last.rules.paths(), w.own},
		{&now.dirs, last.dirs.paths(), w.own},
		{&now.files, last.files.paths(), w.file},
	} {
		var err error
		if *g.to, err = markAll(ctx, g.paths, g.stampOf); err != nil {
			return nil, err
		}
	}
	return now, nil
}

// adopt is now with the paths that git listed after it. A path that now has
// keeps its stamp from before the listing, so that a change during the listing
// is found by the next check. That cannot be told of a path that is new, so
// the result is not settled when there is one.
func (w *Watcher) adopt(ctx context.Context, now *look, p git.Places) (*look, error) {
	next := &look{refs: now.refs, settled: true}
	for _, g := range []struct {
		to      *marks
		known   marks
		paths   []string
		stampOf func(string) stamp
	}{
		{&next.rules, now.rules, p.Rules, w.own},
		{&next.dirs, now.dirs, p.Dirs, w.own},
		{&next.files, now.files, p.Files, w.file},
	} {
		known := make(map[string]stamp, len(g.known))
		for _, m := range g.known {
			known[m.path] = m.stamp
		}
		var err error
		*g.to, err = markAll(ctx, g.paths, func(path string) stamp {
			if s, ok := known[path]; ok {
				return s
			}
			next.settled = false
			return g.stampOf(path)
		})
		if err != nil {
			return nil, err
		}
	}
	return next, nil
}

// clockLag is how far the times of a file system can be behind the clock.
const clockLag = 10 * time.Millisecond

func (w *Watcher) written(ctx context.Context, l *look, from, to time.Time) (bool, error) {
	if at := l.at.Add(-clockLag); at.Before(from) {
		from = at
	}
	for _, g := range []struct {
		m      marks
		follow bool
	}{{l.dirs, true}, {l.files, false}} {
		for i := range g.m {
			if i%ctxEvery == 0 && ctx.Err() != nil {
				return false, context.Cause(ctx)
			}
			// A commit in a repository inside this one leaves its folder as it is.
			if m := g.m[i]; !g.follow && m.mode.IsDir() && w.file(m.path).head != m.head {
				return true, nil
			}
			if fi, err := w.stat(g.m[i].path, g.follow); err == nil {
				if t := fi.ModTime(); !t.Before(from) && !t.After(to) {
					return true, nil
				}
			}
		}
	}
	return false, nil
}
