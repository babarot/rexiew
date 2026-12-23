package changes

import (
	"context"

	"github.com/babarot/rexiew/internal/git"
)

// Scope is what is reviewed: which two versions of the repository are compared.
// Two that are equal by == compare the same. All of them come down to two trees,
// and the rest of the package sees only those, so another way to compare is one
// more type here.
type Scope interface {
	// trees are the two to compare, as they are now.
	trees(ctx context.Context, r repo) (trees, error)
	// revs are the names, other than HEAD, that decide what the trees are.
	revs() []string
}

// trees are two trees to compare.
type trees struct{ from, to git.Tree }

// Uncommitted is the working tree against the commit checked out.
type Uncommitted struct{}

func (Uncommitted) trees(ctx context.Context, r repo) (trees, error) {
	from, err := r.HeadTree(ctx)
	if err != nil {
		return trees{}, err
	}
	return sinceTree(ctx, r, from)
}

func (Uncommitted) revs() []string { return nil }

// Branch is the working tree against where HEAD left the branch Base: all that
// was done since, committed or not. What came to Base after that does not show.
type Branch struct {
	Base string // a branch, or any other name of a commit
}

func (b Branch) trees(ctx context.Context, r repo) (trees, error) {
	from, err := r.MergeBaseTree(ctx, b.Base)
	if err != nil {
		return trees{}, err
	}
	return sinceTree(ctx, r, from)
}

func (b Branch) revs() []string { return []string{b.Base} }

// Commits is what the commits from From to To changed together, both included.
// They are IDs. From is the older one, or To itself.
type Commits struct{ From, To string }

func (c Commits) trees(ctx context.Context, r repo) (trees, error) {
	from, err := r.ParentTree(ctx, c.From)
	if err != nil {
		return trees{}, err
	}
	to, err := r.CommitTree(ctx, c.To)
	return trees{from, to}, err
}

func (Commits) revs() []string { return nil }

// Since is the working tree against a snapshot of it that was taken before. The
// error is git.ErrTreeGone once git has removed that.
type Since struct{ Tree git.Tree }

func (s Since) trees(ctx context.Context, r repo) (trees, error) {
	from, err := r.WholeTree(ctx, s.Tree)
	if err != nil {
		return trees{}, err
	}
	return sinceTree(ctx, r, from)
}

func (Since) revs() []string { return nil }

// sinceTree compares the working tree with from.
func sinceTree(ctx context.Context, r repo, from git.Tree) (trees, error) {
	to, err := r.Snapshot(ctx)
	return trees{from, to}, err
}

// Read is what a scope has at one moment, or why that is not known.
type Read struct {
	Files []git.File
	Err   error
}

// Once reads each of scopes as it is at this moment, whatever the scope of the
// Reader is. The working tree is the same one in all of them. It has nothing to
// do with Next: they can run at the same time, and Next still tells of what
// Once has seen. When more changed than can be shown, that is an error of
// *git.TooManyFilesError.
func (r *Reader) Once(ctx context.Context, scopes ...Scope) []Read {
	ctx, cancel := context.WithTimeoutCause(ctx, readTimeout, timeoutError{})
	defer cancel()
	now := &oneTree{repo: r.repo}
	out := make([]Read, len(scopes))
	for i, s := range scopes {
		t, err := s.trees(ctx, now)
		if err == nil {
			out[i].Files, err = r.repo.Diff(ctx, t.from, t.to)
		}
		out[i].Err = err
	}
	return out
}

// oneTree is a repo whose working tree is read once.
type oneTree struct {
	repo
	taken bool
	tree  git.Tree
	err   error
}

func (o *oneTree) Snapshot(ctx context.Context) (git.Tree, error) {
	if !o.taken {
		o.tree, o.err = o.repo.Snapshot(ctx)
		o.taken = true
	}
	return o.tree, o.err
}
