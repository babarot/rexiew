package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
)

// has makes a scope be read as these files from now on, without a word of it to
// the screen.
func (w *world) has(s changes.Scope, now func(context.Context) ([]git.File, error)) {
	w.read.mu.Lock()
	defer w.read.mu.Unlock()
	if w.read.of == nil {
		w.read.of = map[changes.Scope]func(context.Context) ([]git.File, error){}
	}
	w.read.of[s] = now
}

func (w *world) timesRead() int {
	w.read.mu.Lock()
	defer w.read.mu.Unlock()
	return w.read.once
}

var (
	ofMain = changes.Branch{Base: "main"}
	// movedBase is a branch whose old side has no line of branchCart any more.
	movedBase = changed("cart/cart.go", head+"// another line\n", newCart)
)

// TestStaleElsewhere has the list tell that a comment is stale whose lines are
// of a scope that is not on the screen.
func TestStaleElsewhere(t *testing.T) {
	t.Parallel()
	const says = "why did this go"
	stale := func(w *world) bool {
		w.t.Helper()
		i := w.m.set.List(nil)[0]
		return i.Place.Stale
	}
	written := func(w *world) {
		w.t.Helper()
		scoped(w)
		w.keys("shift+tab")
		w.writes("before the branch", says)
		w.clickOn(" uncommitted")
		w.inScope(changes.Uncommitted{})
	}
	t.Run("the changes are read anew", func(t *testing.T) {
		in(t, 170, 40, nil, func(w *world) {
			written(w)
			if stale(w) {
				t.Fatal("it is stale from the start")
			}
			w.has(ofMain, reads(movedBase))
			w.read.answers <- changes.Update{State: &changes.State{Files: shop()}, Changed: true}
			w.settle()
			if !stale(w) {
				t.Error("nobody looked at it")
			}
			w.keys("C")
			w.want("in branch vs main ·", "stale", says)
			// It is well once its line is back.
			w.keys("esc")
			w.has(ofMain, reads(changed("cart/cart.go", head+branchCart, newCart)))
			w.read.answers <- changes.Update{State: w.m.state, Asked: true}
			w.settle()
			if stale(w) {
				t.Error("it is still stale")
			}
		})
	})
	// The base can move while the files stay, which the reader of another scope
	// has no eye on.
	t.Run("the list is opened", func(t *testing.T) {
		in(t, 170, 40, nil, func(w *world) {
			written(w)
			w.has(ofMain, reads(movedBase))
			w.keys("C")
			w.want("in branch vs main ·", "stale", says)
		})
	})
	t.Run("commits are shown", func(t *testing.T) {
		in(t, 170, 40, nil, func(w *world) {
			scoped(w)
			w.writes("SKU ==", says)
			w.pickCommit()
			w.has(changes.Uncommitted{}, reads(changed("cart/cart.go", oldCart, "// new\n"+newCart)))
			w.keys("C")
			w.want("in uncommitted ·", " 41 ")
		})
	})
	t.Run("it cannot be read", func(t *testing.T) {
		in(t, 170, 40, nil, func(w *world) {
			written(w)
			w.has(ofMain, failsNow)
			w.keys("C")
			w.want("in branch vs main · not looked at ·", says)
			w.wantNot("stale")
			w.keys("esc")
			w.has(ofMain, reads(movedBase))
			w.keys("C")
			w.want("stale")
			w.wantNot("not looked at")
		})
	})
	t.Run("another scope by the time it is read", func(t *testing.T) {
		in(t, 170, 40, nil, func(w *world) {
			written(w)
			w.has(ofMain, func(ctx context.Context) ([]git.File, error) {
				time.Sleep(time.Second)
				return reads(movedBase)(ctx)
			})
			w.keys("C", "esc", "shift+tab") // where its line is still there
			w.pass(3 * time.Second)
			w.want("▎", says)
			if stale(w) {
				t.Error("what was read for another scope moved a comment on the screen")
			}
		})
	})
}

// TestNoReadForNothing reads no other scope when the one on the screen tells of
// all comments.
func TestNoReadForNothing(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.writes("SKU ==", "on a line that is there")
		w.writes("sum += it.Price", "on a line that is not")
		w.files(shop()...)
		w.keys("C", "esc", "r")
		if n := w.timesRead(); n != 0 {
			t.Errorf("%d scopes were read", n)
		}
		w.keys("shift+tab") // where the second one is not
		if n := w.timesRead(); n != 1 {
			t.Errorf("%d scopes were read for one comment", n)
		}
	})
}

// TestSentAsWritten tells when a comment went out without a look at its lines.
func TestSentAsWritten(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"s", "y"} {
		in(t, 170, 40, nil, func(w *world) {
			scoped(w)
			w.writes("SKU ==", "on a line that is there")
			w.keys("shift+tab")
			w.writes("before the branch", "why did this go")
			w.keys(key)
			w.want(map[string]string{"s": "sent 2 comments", "y": "copied 2 comments"}[key])
			w.wantNot("as it was written")
		})
		in(t, 170, 40, nil, func(w *world) {
			scoped(w)
			w.writes("SKU ==", "on a line that is there")
			w.keys("shift+tab")
			w.writes("before the branch", "why did this go")
			w.has(ofMain, failsNow)
			w.keys(key)
			w.want("2 comments", "· 1 is as it was written: its scope could not be read")
		})
	}
}

// TestThereAndBack leaves a scope and is back before the reader got to know.
func TestThereAndBack(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.take(keyPress("shift+tab"))
		w.take(keyPress("shift+tab"))
		w.take(keyPress("shift+tab"))
		w.settle()
		w.inScope(changes.Uncommitted{})
		w.want("cart/cart.go", "Changes (4)")
	})
}

// TestReadAgainWhileLoading does not have r wait for the read it is to be a way
// out of.
func TestReadAgainWhileLoading(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.keys("j", "r")
		if w.read.asked != 1 {
			t.Errorf("r asked %d times for another read", w.read.asked)
		}
		w.keys("c", "r")
		if w.read.asked != 1 {
			t.Error("a letter of a comment asked for another read")
		}
		w.files(shop()...)
		if d, ok := w.m.diff.Writing(); !ok || !strings.HasPrefix(d.Text, "r") {
			t.Errorf("the comment has %q", d.Text)
		}
	})
}

func TestUntoldByTheScreen(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.writes("SKU ==", "new")
		w.writes("sum += it.Price", "old")
		w.pickCommit()
		w.writes("in one commit", "commit")
		for _, tt := range []struct {
			view comment.View
			want string
		}{
			{uncommitted, ""},
			{comment.View{Scope: comment.Branch, Base: "main"}, "old"},
			{w.m.view, "new old"},
		} {
			var got []string
			for _, i := range comment.Untold(w.m.set.List(nil), comment.Now{View: tt.view}) {
				got = append(got, i.Text)
			}
			slices.Sort(got)
			if got := strings.Join(got, " "); got != tt.want {
				t.Errorf("%+v does not tell of %q, want %q", tt.view, got, tt.want)
			}
		}
	})
}
