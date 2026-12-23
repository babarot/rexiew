package git

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Tree is the ID of a tree: the files of the repository at one point. Any two
// can be compared with Diff.
type Tree string

// ErrNoCommits is the error of what needs a commit in a repository that has
// none.
var ErrNoCommits = errors.New("no commits yet")

// plainError says what an exit code of git means, in place of the code.
type plainError struct {
	msg string
	err error
}

func (e *plainError) Error() string { return e.msg }
func (e *plainError) Unwrap() error { return e.err }

// CommitTree is the tree of the commit rev, a name such as "main" or an ID.
func (r *Repo) CommitTree(ctx context.Context, rev string) (Tree, error) {
	id, err := r.resolve(ctx, rev, "tree")
	return Tree(id), err
}

// HeadTree is the tree of the commit checked out, or the empty tree when
// there is no commit yet.
func (r *Repo) HeadTree(ctx context.Context) (Tree, error) {
	t, err := r.CommitTree(ctx, "HEAD")
	if err == nil {
		return t, nil
	}
	if r.unborn(ctx) {
		return r.emptyTree(ctx)
	}
	return "", err
}

// ParentTree is the tree of the first parent of the commit rev, or the empty
// tree when it has no parent.
func (r *Repo) ParentTree(ctx context.Context, rev string) (Tree, error) {
	commit, err := r.resolve(ctx, rev, "commit")
	if err != nil {
		return "", err
	}
	// The commit is asked for its parents, since rev^ fails in the same way
	// when it has none and when the parent is missing. A missing parent taken
	// for none would show every file as added.
	out, err := r.git(ctx, "rev-parse", commit+"^@")
	if err != nil {
		return "", err
	}
	parent, _, _ := strings.Cut(out, "\n")
	if parent != "" {
		return r.CommitTree(ctx, parent)
	}
	// Where the history of a shallow clone is cut, git shows a commit without
	// the parents it has.
	raw, err := r.git(ctx, "cat-file", "commit", commit)
	if err != nil {
		return "", err
	}
	header, _, _ := strings.Cut(raw, "\n\n")
	if strings.Contains(header, "\nparent ") {
		return "", fmt.Errorf("the commit before %.7s is not in this shallow clone", commit)
	}
	return r.emptyTree(ctx)
}

// MergeBaseTree is the tree where HEAD left the branch base: that of their
// best common ancestor. The error is ErrNoCommits when HEAD has no commit.
func (r *Repo) MergeBaseTree(ctx context.Context, base string) (Tree, error) {
	out, err := r.git(ctx, "merge-base", "--end-of-options", base, "HEAD")
	switch {
	case err == nil:
		return r.CommitTree(ctx, strings.TrimSpace(out))
	case r.unborn(ctx):
		return "", ErrNoCommits
	case exitedWith(err, 1):
		return "", &plainError{base + " and HEAD have no commit in common", err}
	}
	return "", err
}

// resolve is the ID of the object of the given kind that rev names.
func (r *Repo) resolve(ctx context.Context, rev, kind string) (string, error) {
	// rev can start with a dash, and must not be read as an option.
	out, err := r.git(ctx, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{"+kind+"}")
	if exitedWith(err, 1) {
		return "", &plainError{fmt.Sprintf("no commit %q in this repository", rev), err}
	}
	return strings.TrimSpace(out), err
}

// unborn tells whether HEAD is on a branch that has no commit yet. A HEAD that
// is broken in some way is not: taken for one, it would show every file as
// added.
func (r *Repo) unborn(ctx context.Context) bool {
	_, err := r.git(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	if !exitedWith(err, 1) {
		return false
	}
	// A broken ref fails here, and one that is not there does not.
	_, err = r.git(ctx, "symbolic-ref", "--quiet", "HEAD")
	return err == nil
}

// emptyTree is the tree with no files. Git knows it without it being written.
// It is asked for, since the ID depends on the hash the repository uses.
func (r *Repo) emptyTree(ctx context.Context) (Tree, error) {
	out, err := r.git(ctx, "hash-object", "-t", "tree", "--stdin")
	return Tree(strings.TrimSpace(out)), err
}
