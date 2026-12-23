package git

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Branch is a branch as a list shows it.
type Branch struct {
	Name    string    // as git takes it: "main", "origin/main"
	Time    time.Time // of its last commit
	Current bool      // the one checked out, or what origin has of it
}

const (
	localRefs  = "refs/heads/"
	remoteRefs = "refs/remotes/"
	originRefs = remoteRefs + "origin/"
)

// Branches are the branches there are to compare with, the one with the latest
// commit first: those of origin, and the local ones that origin does not have.
// A branch is compared with to see what is not in it yet, and of two with one
// name that is the one that others see.
func (r *Repo) Branches(ctx context.Context) ([]Branch, error) {
	out, err := r.git(ctx, "for-each-ref", "--sort=-committerdate",
		"--format=%(refname)%00%(committerdate:unix)", originRefs, localRefs)
	if err != nil {
		return nil, err
	}
	current, err := r.CurrentBranch(ctx)
	if err != nil {
		return nil, err
	}
	var all []Branch
	onOrigin := map[string]bool{}
	for l := range strings.Lines(out) {
		ref, date, ok := strings.Cut(strings.TrimSuffix(l, "\n"), "\x00")
		if !ok || ref == originRefs+"HEAD" {
			continue
		}
		b := Branch{Name: strings.TrimPrefix(ref, localRefs)}
		name := b.Name
		if on, ok := strings.CutPrefix(ref, originRefs); ok {
			b.Name, name = "origin/"+on, on
			onOrigin[on] = true
		}
		b.Current = current != "" && name == current
		// It is empty for a ref that names no commit.
		if sec, err := strconv.ParseInt(date, 10, 64); err == nil {
			b.Time = time.Unix(sec, 0)
		}
		all = append(all, b)
	}
	return slices.DeleteFunc(all, func(b Branch) bool { return onOrigin[b.Name] }), nil
}

// CurrentBranch is the name of the branch checked out, also of one that has no
// commit yet, and empty when a commit is checked out and no branch.
func (r *Repo) CurrentBranch(ctx context.Context) (string, error) {
	ref, err := r.git(ctx, "symbolic-ref", "--quiet", "HEAD")
	if exitedWith(err, 1) {
		return "", nil
	}
	return strings.TrimPrefix(strings.TrimSpace(ref), localRefs), err
}

// DefaultBase is the branch to compare with when none was chosen: the default
// one of origin, or the first there is of the usual names. In a repository with
// none of these it is HEAD.
func (r *Repo) DefaultBase(ctx context.Context) (string, error) {
	var names []string
	ref, err := r.git(ctx, "symbolic-ref", "--quiet", originRefs+"HEAD")
	if name, ok := strings.CutPrefix(strings.TrimSpace(ref), remoteRefs); ok && err == nil {
		names = append(names, name)
	}
	for _, name := range append(names, "main", "master", "trunk", "origin/main", "origin/master") {
		// The branch origin/HEAD names is gone once a fetch pruned it.
		if _, err := r.resolve(ctx, name, "commit"); err == nil {
			return name, nil
		}
	}
	return "HEAD", context.Cause(ctx)
}

// baseName is where the base that was chosen is kept: its name, and not the
// commit, which would be compared with for ever while the branch goes on.
const baseName = "base"

// SavedBase is the base that SaveBase kept, or empty when there is none. It may
// name a branch that is gone since. What is there and is no name counts as none.
func (r *Repo) SavedBase(ctx context.Context) (string, error) {
	name, err := r.kept(ctx, baseName)
	if err != nil || !isRevision(name) {
		return "", err
	}
	return name, nil
}

// SaveBase keeps name as the base of this worktree.
func (r *Repo) SaveBase(ctx context.Context, name string) error {
	if !isRevision(name) {
		return fmt.Errorf("%q cannot be a base", name)
	}
	return r.keep(ctx, baseName, name)
}

// isRevision tells whether name can be that of a branch or a commit. What is
// kept in the repository can come from anywhere, and is shown on the screen.
func isRevision(name string) bool {
	return name != "" && len(name) < 1<<10 && !strings.ContainsFunc(name, func(c rune) bool { return c <= ' ' || c == 0x7f })
}
