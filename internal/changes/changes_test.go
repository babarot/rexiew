package changes

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/gittest"
)

var quiet = slog.New(slog.DiscardHandler)

func open(tb testing.TB, dir string) *git.Repo {
	tb.Helper()
	r, err := git.Open(tb.Context(), gittest.Env(tb), quiet, dir)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = r.Close() })
	return r
}

// next is what Next gives. It fails after three minutes, which is longer than
// a Reader ever waits by itself.
func next(tb testing.TB, r *Reader) Update {
	tb.Helper()
	ctx, cancel := context.WithTimeout(tb.Context(), 3*time.Minute)
	defer cancel()
	u, err := r.Next(ctx)
	if err != nil {
		tb.Fatal(err)
	}
	return u
}

// listed is the files of s as a list shows them.
func listed(s *State) string {
	var out []string
	for _, f := range s.Files {
		out = append(out, fmt.Sprintf("%s %s +%d -%d", f.Status, f.Path, f.Added, f.Deleted))
	}
	return strings.Join(out, "\n")
}

func TestUncommitted(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, dir)
	gittest.Write(t, dir, ".gitignore", "*.log\n")
	gittest.Write(t, dir, "a.go", "package a\n\nvar x = 1\n")
	gittest.Write(t, dir, "gone.txt", "one\ntwo\n")
	gittest.Write(t, dir, "old.txt", "1\n2\n3\n4\n")
	gittest.Commit(t, dir, "a")
	gittest.Write(t, dir, "a.go", "package a\n\nvar x = 2\nvar y = 3\n")
	gittest.Write(t, dir, "bin.dat", "a\x00b\n")
	gittest.Write(t, dir, "empty.txt", "")
	gittest.Write(t, dir, "huge.txt", strings.Repeat("x\n", git.MaxFileLines+1))
	gittest.Write(t, dir, "x.log", "ignored\n")
	for _, err := range []error{
		os.Remove(filepath.Join(dir, "gone.txt")),
		os.Rename(filepath.Join(dir, "old.txt"), filepath.Join(dir, "sub.txt")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	u := next(t, NewReader(open(t, dir), Uncommitted{}, quiet))
	if !u.Changed || u.Err != nil || u.Asked {
		t.Errorf("the first Update is %+v", u)
	}
	want := `M a.go +2 -1
A bin.dat +0 -0
A empty.txt +0 -0
D gone.txt +0 -2
A huge.txt +0 -0
R sub.txt +0 -0`
	if got := listed(u.State); got != want {
		t.Errorf("the files are\n%s\nwant\n%s", got, want)
	}
	if u.State.Head != (git.Commit{}) {
		t.Errorf("Head = %+v beside the files that changed", u.State.Head)
	}
}

func TestNoChanges(t *testing.T) {
	t.Parallel() // it waits for a real second or more
	dir := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, dir)
	r := NewReader(open(t, dir), Uncommitted{}, quiet)
	if s := next(t, r).State; !reflect.DeepEqual(s, &State{}) {
		t.Errorf("with no commit and no file, State = %+v", s)
	}
	// The tree stays the empty one.
	gittest.Commit(t, dir, "first")
	u := next(t, r)
	if s := u.State; !u.Changed || s.Head.Subject != "first" || s.Head.ID == "" || len(s.Files) != 0 {
		t.Errorf("after an empty commit: %+v", s)
	}
}

// TestFollows changes a repository in the ways an agent does and waits for
// each to show, on the real clock.
func TestFollows(t *testing.T) {
	t.Parallel() // it waits for a real second or more
	dir := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, dir)
	gittest.Write(t, dir, "a.txt", "one\n")
	gittest.Commit(t, dir, "first")
	r := NewReader(open(t, dir), Uncommitted{}, quiet)
	next(t, r)

	until := func(what, want string) *State {
		t.Helper()
		for start := time.Now(); ; {
			r.due = time.Time{} // the rest after a read is long on a busy machine
			u := next(t, r)
			if u.Err != nil {
				t.Fatalf("%s: %v", what, u.Err)
			}
			if listed(u.State) == want {
				return u.State
			}
			if time.Since(start) > 20*time.Second {
				t.Fatalf("%s: the files are\n%s\nwant\n%s", what, listed(u.State), want)
			}
		}
	}
	gittest.Write(t, dir, "a.txt", "one\ntwo\n")
	gittest.Write(t, dir, "new/b.txt", "bee\n")
	first := until("an edit and a new file", "M a.txt +1 -0\nA new/b.txt +1 -0")

	gittest.Write(t, dir, "new/b.txt", "bee\nsea\n")
	second := until("one more edit", "M a.txt +1 -0\nA new/b.txt +2 -0")
	if first.Files[0] != second.Files[0] || first.Files[1] == second.Files[1] {
		t.Error("== does not tell the file that changed from the one that did not")
	}

	gittest.Commit(t, dir, "second")
	if s := until("a commit", ""); s.Head.Subject != "second" {
		t.Errorf("after the commit, Head = %+v", s.Head)
	}
}

// TestGoneAfterRefresh makes a file that is there for the read asked for and
// gone right after it, and has to disappear from the screen again.
func TestGoneAfterRefresh(t *testing.T) {
	t.Parallel() // it waits for a real second or more
	dir := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, dir)
	gittest.Write(t, dir, "a.txt", "one\n")
	gittest.Commit(t, dir, "first")
	r := NewReader(open(t, dir), Uncommitted{}, quiet)
	next(t, r)
	gittest.Write(t, dir, "fresh.txt", "x\n")
	r.Refresh()
	if u := next(t, r); !u.Asked || listed(u.State) != "A fresh.txt +1 -0" {
		t.Fatalf("Refresh gave %+v:\n%s", u, listed(u.State))
	}
	if err := os.Remove(filepath.Join(dir, "fresh.txt")); err != nil {
		t.Fatal(err)
	}
	if u := next(t, r); listed(u.State) != "" {
		t.Errorf("the file that is gone is still there:\n%s", listed(u.State))
	}
}

func TestSince(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "repo")
	gittest.Init(t, dir)
	gittest.Write(t, dir, "a.txt", "one\n")
	gittest.Commit(t, dir, "one")
	gittest.Write(t, dir, "mine.txt", "from before the turn\n")
	g := open(t, dir)
	from, err := g.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	gittest.Write(t, dir, "a.txt", "one\ntwo\n")
	r := NewReader(g, Since{from}, quiet)
	if u := next(t, r); u.Err != nil || listed(u.State) != "M a.txt +1 -0" {
		t.Errorf("%v, %v", listed(u.State), u.Err)
	}
	gittest.Commit(t, dir, "two") // changes no file
	r.Refresh()
	if u := next(t, r); u.Err != nil || listed(u.State) != "M a.txt +1 -0" {
		t.Errorf("after a commit: %v, %v", listed(u.State), u.Err)
	}
	gittest.Write(t, dir, "never.txt", "committed\n")
	if from, err = g.Snapshot(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "never.txt")); err != nil {
		t.Fatal(err)
	}
	gittest.Git(t, dir, "prune", "--expire=now")
	r.SetScope(Since{from})
	if u := next(t, r); !errors.Is(u.Err, git.ErrTreeGone) || u.State != nil {
		t.Errorf("once git has removed it: %+v", u)
	}
}
