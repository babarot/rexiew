package changes

import (
	"context"
	"errors"
	"testing"
	"time"
)

func since(u Update) string {
	if u.State == nil || len(u.State.Files) == 0 {
		return ""
	}
	return u.State.Files[0].Path
}

// TestSetScope changes the scope at each moment a Reader can be at.
func TestSetScope(t *testing.T) {
	branch := Branch{"main"}
	want := func(t *testing.T, r *Reader, s Scope, path string) {
		t.Helper()
		if u := next(t, r); u.Scope != s || since(u) != path || !u.Changed || u.Err != nil {
			t.Errorf("Next = %+v, want the changes %s", u, path)
		}
	}
	t.Run("before the first read", func(t *testing.T) {
		inWorld(t, func(t *testing.T, w *world, r *Reader) {
			r.SetScope(branch)
			want(t, r, branch, "since main")
			if w.watched != branch {
				t.Errorf("the watcher is of %+v", w.watched)
			}
			if w.reads != 1 {
				t.Errorf("%d reads", w.reads)
			}
		})
	})
	t.Run("while it waits", func(t *testing.T) {
		inWorld(t, func(t *testing.T, w *world, r *Reader) {
			next(t, r)
			time.AfterFunc(300*time.Millisecond, func() { r.SetScope(branch) })
			start := time.Now()
			want(t, r, branch, "since main")
			if took := time.Since(start); took > 400*time.Millisecond {
				t.Errorf("it came after %v", took)
			}
			nothing(t, r, time.Minute)
		})
	})
	t.Run("in a rest after a slow read", func(t *testing.T) {
		inWorld(t, func(t *testing.T, w *world, r *Reader) {
			next(t, r)
			w.took = 5 * time.Second
			w.write(2)
			next(t, r)
			w.took = 0
			r.SetScope(branch)
			start := time.Now()
			want(t, r, branch, "since main")
			if took := time.Since(start); took > time.Second {
				t.Errorf("it came after %v", took)
			}
		})
	})
	t.Run("during a read", func(t *testing.T) {
		inWorld(t, func(t *testing.T, w *world, r *Reader) {
			next(t, r)
			w.write(2)
			w.took = 30 * time.Second
			w.onSnapshot = func() {
				w.onSnapshot = nil
				time.AfterFunc(time.Second, func() { w.took = 0; r.SetScope(branch) })
			}
			start := time.Now()
			want(t, r, branch, "since main")
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("the read of the scope before was waited for: %v", took)
			}
		})
	})
	t.Run("when a read is done", func(t *testing.T) {
		inWorld(t, func(t *testing.T, w *world, r *Reader) {
			next(t, r)
			w.write(2)
			w.onWritten = func() { w.onWritten = nil; r.SetScope(branch) }
			want(t, r, branch, "since main")
		})
	})
	t.Run("there and back during a read", func(t *testing.T) {
		inWorld(t, func(t *testing.T, w *world, r *Reader) {
			next(t, r)
			w.write(2)
			w.onSnapshot = func() { w.onSnapshot = nil; r.SetScope(branch); r.SetScope(Uncommitted{}) }
			want(t, r, Uncommitted{}, "since 0")
			nothing(t, r, time.Minute)
		})
	})
	// Whoever asks has nothing on the screen by then, though the reader never
	// got to the other scope and has nothing new to tell.
	t.Run("there and back before a read", func(t *testing.T) {
		inWorld(t, func(t *testing.T, w *world, r *Reader) {
			next(t, r)
			r.SetScope(branch)
			r.SetScope(Uncommitted{})
			want(t, r, Uncommitted{}, "since 0")
			nothing(t, r, time.Minute)
		})
	})
	t.Run("there and back while it waits", func(t *testing.T) {
		inWorld(t, func(t *testing.T, w *world, r *Reader) {
			next(t, r)
			time.AfterFunc(300*time.Millisecond, func() { r.SetScope(branch); r.SetScope(Uncommitted{}) })
			want(t, r, Uncommitted{}, "since 0")
			nothing(t, r, time.Minute)
		})
	})
	t.Run("to the same one", func(t *testing.T) {
		inWorld(t, func(t *testing.T, w *world, r *Reader) {
			next(t, r)
			r.SetScope(Uncommitted{})
			want(t, r, Uncommitted{}, "since 0")
			nothing(t, r, time.Minute)
		})
	})
}

// A Refresh that a change of scope came after is answered with the new one.
func TestSetScopeAfterRefresh(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		next(t, r)
		r.Refresh()
		w.onSnapshot = func() { w.onSnapshot = nil; r.SetScope(Branch{"main"}) }
		if u := next(t, r); !u.Asked || since(u) != "since main" {
			t.Errorf("Next = %+v", u)
		}
		nothing(t, r, time.Minute)
	})
}

// TestScopeFails goes to a scope that cannot be read, which gets well by
// itself, and leaves one that still fails.
func TestScopeFails(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		next(t, r)
		w.lost = "main"
		r.SetScope(Branch{"main"})
		u := next(t, r)
		if u.Err == nil || u.State != nil || u.Scope != (Branch{"main"}) {
			t.Errorf("Next = %+v, want no State of the scope before", u)
		}
		nothing(t, r, 10*time.Minute)
		w.lost = ""
		if u := next(t, r); u.Err != nil || since(u) != "since main" || !u.Changed {
			t.Errorf("once it is there again: %+v", u)
		}

		w.lost = "main"
		w.write(2)
		if u := next(t, r); u.Err == nil {
			t.Errorf("Next = %+v", u)
		}
		time.Sleep(time.Hour)
		r.SetScope(Uncommitted{})
		start := time.Now()
		if u := next(t, r); u.Err != nil || since(u) != "since 0" || time.Since(start) > time.Second {
			t.Errorf("after %v: %+v", time.Since(start), u)
		}
	})
}

// The commits chosen do not change when the files do.
func TestCommitsStayTheSame(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		r.SetScope(Commits{From: "3", To: "4"})
		if u := next(t, r); since(u) != "since before 3" || added(u) != 4 {
			t.Errorf("Next = %+v", u)
		}
		w.write(9)
		nothing(t, r, time.Minute)
		if w.reads != 0 || w.diffs != 1 {
			t.Errorf("the working tree was read %d times, and %d were compared", w.reads, w.diffs)
		}
	})
}

// A stop in the middle of a change of scope leaves nothing of the old one.
func TestSetScopeWhileStopped(t *testing.T) {
	inWorld(t, func(t *testing.T, w *world, r *Reader) {
		next(t, r)
		w.write(2)
		ctx, cancel := context.WithCancel(t.Context())
		w.onSnapshot = func() { w.onSnapshot = nil; r.SetScope(Branch{"main"}); cancel() }
		if _, err := r.Next(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if u := next(t, r); since(u) != "since main" || added(u) != 2 {
			t.Errorf("Next = %+v", u)
		}
	})
}
