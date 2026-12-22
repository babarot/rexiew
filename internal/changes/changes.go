// Package changes is what there is to review: which files changed, kept up to
// date with the repository, and each of them ready to draw. It knows nothing
// of the screen.
//
// Its calls block, and each gives one answer, so that a program with a loop
// of events makes one event of each call. Reader.Next waits for the next
// thing to show; the program calls it again when it has taken in the last
// one, so answers can neither pile up nor come out of order, and nothing is
// left running once the context of a call ends.
package changes

import (
	"cmp"
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/git"
)

// File is a changed file with how many lines it gained and lost. Both are 0
// when its text is left out. Two Files are equal by == when there is no
// difference between them to show.
type File struct {
	git.File
	Added, Deleted int
}

// State is the changes as they were at one time. It is never changed once it
// is given.
type State struct {
	Files []File // sorted by path
	// TooMany is how many files changed when that is more than can be shown.
	// Files is empty then.
	TooMany int
	// Head is the commit checked out, to tell what came last when nothing
	// changed since. It is only known when no file changed, and is zero when
	// there is no commit.
	Head git.Commit
}

// empty tells whether nothing changed.
func (s *State) empty() bool { return len(s.Files) == 0 && s.TooMany == 0 }

func (s *State) equal(other *State) bool {
	return other != nil && s.TooMany == other.TooMany && s.Head == other.Head && slices.Equal(s.Files, other.Files)
}

// repo is what a Reader needs of a *git.Repo.
type repo interface {
	HeadTree(ctx context.Context) (git.Tree, error)
	HeadCommit(ctx context.Context) (git.Commit, error)
	Snapshot(ctx context.Context) (git.Tree, error)
	Diff(ctx context.Context, from, to git.Tree) ([]git.File, error)
}

// trees are two trees to compare.
type trees struct{ from, to git.Tree }

// scope finds the trees to compare. Whatever is reviewed comes down to two
// trees, and all the rest of the package sees only those.
type scope func(ctx context.Context, r repo) (trees, error)

// uncommitted is the working tree against the commit checked out.
func uncommitted(ctx context.Context, r repo) (trees, error) {
	from, err := r.HeadTree(ctx)
	if err != nil {
		return trees{}, err
	}
	to, err := r.Snapshot(ctx)
	return trees{from, to}, err
}

// load is the State between two trees. What last has of a file whose content
// is the same is taken from there; last can be nil.
func load(ctx context.Context, r repo, t trees, last *State) (*State, error) {
	files, err := r.Diff(ctx, t.from, t.to)
	if e, ok := errors.AsType[*git.TooManyFilesError](err); ok {
		return &State{TooMany: e.Count}, nil
	}
	if err != nil {
		return nil, err
	}
	s := &State{}
	if len(files) == 0 {
		s.Head, err = r.HeadCommit(ctx)
		if err != nil && !errors.Is(err, git.ErrNoCommits) {
			return nil, err
		}
		return s, nil
	}
	s.Files, err = count(ctx, files, last)
	return s, err
}

// content tells the difference within a file from any other. The same IDs
// have the same difference, whatever the file is called.
type content struct{ old, new string }

func contentOf(f git.File) content { return content{f.Old.ID, f.New.ID} }

// count is files with their numbers of lines, taken from last where it has
// them.
func count(ctx context.Context, files []git.File, last *State) ([]File, error) {
	known := map[content]File{}
	if last != nil {
		for _, f := range last.Files {
			// One left out for want of room can have its text now.
			if f.Skip == git.NotSkipped {
				known[contentOf(f.File)] = f
			}
		}
	}
	out := make([]File, len(files))
	var todo []*File
	for i, f := range files {
		out[i].File = f
		if f.Skip != git.NotSkipped {
			continue
		}
		if k, ok := known[contentOf(f)]; ok {
			out[i].Added, out[i].Deleted = k.Added, k.Deleted
			continue
		}
		todo = append(todo, &out[i])
	}
	// The long ones first, so that none is left to one processor at the end.
	slices.SortStableFunc(todo, func(a, b *File) int {
		return cmp.Compare(b.Old.Lines+b.New.Lines, a.Old.Lines+a.New.Lines)
	})
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(todo)) {
		wg.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(todo) {
					return
				}
				f := todo[i]
				d := diff.Compare(f.Old.Text, f.New.Text)
				f.Added, f.Deleted = d.Added, d.Deleted
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	return out, nil
}
