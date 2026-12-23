package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
)

// uncommitted is the view that a screen starts with.
var uncommitted = comment.View{Scope: comment.Uncommitted}

// refs are the branches and commits of a repository that is only made up. Each
// answer takes as long as wait says.
type refs struct {
	mu       sync.Mutex
	wait     time.Duration
	branches []git.Branch
	base     string // the default one
	saved    string
	history  git.History
	branch   string
	revs     map[string]string // the commits that names stand for
	err      error             // of all but what is saved
	saveErr  error
	asked    []string // the revisions that were looked for
}

// sha is the full ID of a commit that starts with s.
func sha(s string) string { return s + strings.Repeat("0", 40-len(s)) }

func newRefs() *refs {
	// The clock of a bubble starts here.
	now := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	const day = 24 * time.Hour
	r := &refs{base: "main", branch: "feat/cart-total", revs: map[string]string{"HEAD~2": sha("e4b19c0")}}
	for _, b := range []git.Branch{
		{Name: "feat/cart-total", Time: ago(5 * time.Minute), Current: true},
		{Name: "develop", Time: ago(3 * time.Hour)},
		{Name: "main", Time: ago(2 * day)},
		{Name: "release/1.4", Time: ago(12 * day)},
		{Name: "fix/rounding-of-prices-with-a-very-long-name-that-has-no-room", Time: ago(40 * day)},
		{Name: "old/日本語のブランチ", Time: ago(800 * day)},
	} {
		r.branches = append(r.branches, b)
		r.revs[b.Name] = sha("aaaaaaa")
	}
	r.history = git.History{Since: true}
	for i, c := range []struct {
		id, subject, author string
		merge               bool
	}{
		{"5c1a9e2", "cart: test Remove with a SKU that is not in the cart at all, and with one that is", "Aki", false},
		{"8d0e4b7", "cart: add Remove", "Aki", false},
		{"b11f0c4", "Merge branch 'main' into feat/cart-total", "Aki", true},
		{"2e8c6a1", "cart: count the quantity", "日本語の長い名前の作者さん", false},
		{"0a9d3f5", "price: round half up", "Robin", false},
		{"77c2e10", "cart: say what Total does", "Aki", false},
	} {
		r.history.Commits = append(r.history.Commits, git.Commit{ID: sha(c.id), Short: c.id, Subject: c.subject, Author: c.author,
			Merge: c.merge, Time: ago(time.Duration(i*i*7+1) * time.Hour)})
	}
	return r
}

// withRefs starts the world with other branches and commits.
func withRefs(change func(*refs)) func(*Options) {
	return func(o *Options) {
		r := newRefs()
		change(r)
		o.Refs = r
	}
}

func (r *refs) set(f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	f()
}

func (r *refs) late(ctx context.Context) error {
	r.mu.Lock()
	wait := r.wait
	r.mu.Unlock()
	select {
	case <-time.After(wait):
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

func (r *refs) Branches(ctx context.Context) ([]git.Branch, error) {
	err := r.late(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return append([]git.Branch(nil), r.branches...), nil
}

func (r *refs) CurrentBranch(ctx context.Context) (string, error) { return r.branch, r.late(ctx) }

func (r *refs) DefaultBase(ctx context.Context) (string, error) {
	err := r.late(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case err != nil:
		return "", err
	case r.base == "":
		return "", errors.New("no base branch found")
	}
	return r.base, nil
}

func (r *refs) SavedBase(context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saved, nil
}

func (r *refs) SaveBase(_ context.Context, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.saveErr == nil {
		r.saved = name
	}
	return r.saveErr
}

func (r *refs) History(ctx context.Context, _ string) (git.History, error) {
	err := r.late(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.history, err
}

func (r *refs) FindCommit(ctx context.Context, rev string) (git.Commit, error) {
	r.mu.Lock()
	r.asked = append(r.asked, rev)
	r.mu.Unlock()
	if err := r.late(ctx); err != nil {
		return git.Commit{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := r.revs[rev]
	if !ok {
		return git.Commit{}, fmt.Errorf("no commit %q", rev)
	}
	return git.Commit{ID: id, Short: id[:7]}, nil
}
