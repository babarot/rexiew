package git

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/babarot/rexiew/internal/run"
)

// turnName is where the last turn is kept.
const turnName = "turn"

// ErrTreeGone is the error of WholeTree for a tree of which git has removed a
// part.
var ErrTreeGone = errors.New("git has removed the snapshot")

// Turn is the last turn of the agents, as it is kept for the next run.
type Turn struct {
	// Tree is how the files were when it began, and empty when that is not
	// known.
	Tree Tree
	// Began is when that was, and Sure until when no later turn can have
	// begun. Both are zero when that is not known.
	Began, Sure time.Time
}

// SavedTurn is what SaveTurn kept, or the zero value when there is nothing. What
// is there and has no ID counts as nothing. The tree may be gone since, which
// WholeTree tells.
func (r *Repo) SavedTurn(ctx context.Context) (Turn, error) {
	line, err := r.kept(ctx, turnName)
	if err != nil {
		return Turn{}, err
	}
	id, times, _ := strings.Cut(line, " ")
	if !isID(id) {
		return Turn{}, nil
	}
	t := Turn{Tree: Tree(id)}
	began, sure, _ := strings.Cut(times, " ")
	from, err1 := time.Parse(time.RFC3339Nano, began)
	to, err2 := time.Parse(time.RFC3339Nano, sure)
	if err1 == nil && err2 == nil {
		t.Began, t.Sure = from, to
	}
	return t, nil
}

// SaveTurn keeps the last turn of this worktree.
func (r *Repo) SaveTurn(ctx context.Context, t Turn) error {
	if t.Tree == "" {
		return r.keep(ctx, turnName, "")
	}
	if !isID(string(t.Tree)) {
		return fmt.Errorf("%q cannot be a tree", t.Tree)
	}
	return r.keep(ctx, turnName, fmt.Sprintf("%s %s %s", t.Tree, t.Began.UTC().Format(time.RFC3339Nano), t.Sure.UTC().Format(time.RFC3339Nano)))
}

// isID tells whether s can be the whole ID of an object, by either hash.
func isID(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}

// WholeTree is t, once all that is in it is known to be there. Nothing keeps a
// snapshot alive, so git removes it some weeks later, or at once when it is
// told to prune. The error is ErrTreeGone then.
func (r *Repo) WholeTree(ctx context.Context, t Tree) (Tree, error) {
	if !isID(string(t)) {
		return "", ErrTreeGone
	}
	// A partial clone lacks some objects on purpose, and gets them when they
	// are needed. With that allowed, a tree that is not there is no error, so it
	// is asked for alone.
	_, err := r.git(ctx, "cat-file", "-e", string(t)+"^{tree}")
	if err == nil {
		_, err = r.git(ctx, "rev-list", "--objects", "--quiet", "--missing=allow-promisor", string(t))
	}
	if _, exited := run.ExitCode(err); exited {
		return "", &plainError{ErrTreeGone.Error(), errors.Join(ErrTreeGone, err)}
	}
	return t, err
}
