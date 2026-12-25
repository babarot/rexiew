package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

const branchCart = "// before the branch\n"

var (
	oneCommit  = changes.Commits{From: sha("8d0e4b7"), To: sha("8d0e4b7")}
	twoCommits = changes.Commits{From: sha("8d0e4b7"), To: sha("5c1a9e2")}
)

// scoped has every scope of a repository read at once: the branch has a file
// more than what is not committed, and other old lines, and the commits have
// one file each.
func scoped(w *world) {
	w.t.Helper()
	uncommitted := shop()
	branch := []changes.File{changed("cart/cart.go", head+branchCart, newCart), changed("cart/price.go", "", "package cart\n// price\n"), uncommitted[2]}
	states := map[changes.Scope][]changes.File{
		changes.Uncommitted{}:          uncommitted,
		changes.Branch{Base: "main"}:   branch,
		changes.Branch{Base: "HEAD~2"}: uncommitted[2:],
		oneCommit:                      {changed("cart/cart.go", oldCart, oldCart+"// in one commit\n")},
		twoCommits:                     {changed("cart/cart.go", oldCart, oldCart+"// in two commits\n")},
	}
	w.read.first = func(s changes.Scope) changes.Update {
		return changes.Update{Scope: s, State: &changes.State{Files: states[s]}, Changed: true}
	}
	w.files(uncommitted...)
	w.read.mu.Lock()
	defer w.read.mu.Unlock()
	w.read.of = map[changes.Scope]func(context.Context) ([]git.File, error){}
	for s, files := range states {
		w.read.of[s] = reads(files...)
	}
}

// inScope fails unless this is the scope on the screen and the one that is read.
func (w *world) inScope(want changes.Scope) {
	w.t.Helper()
	if got := scopeOf(w.m.view); got != want {
		w.t.Fatalf("the scope is %+v, want %+v", got, want)
	}
	w.read.mu.Lock()
	defer w.read.mu.Unlock()
	if got := w.read.at(); got != want {
		w.t.Fatalf("the reader is at %+v, want %+v", got, want)
	}
}

// pickCommit chooses the commit with the subject "cart: add Remove".
func (w *world) pickCommit() {
	w.t.Helper()
	w.keys("G", "j", "enter")
	w.inScope(oneCommit)
}

func TestRound(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			scoped(w)
			w.keys("shift+tab")
			w.inScope(changes.Branch{Base: "main"})
			w.want("main", "cart/")
			w.keys("shift+tab")
			w.want("Waiting for the first turn")
			w.keys("shift+tab")
			w.inScope(changes.Uncommitted{})

			// The commits are in the round once some were chosen.
			w.pickCommit()
			w.want("// in one commit")
			w.keys("shift+tab")
			w.inScope(changes.Uncommitted{})
			w.keys("shift+tab", "shift+tab", "shift+tab")
			w.inScope(oneCommit)
		})
	}
}

func TestScopeScreens(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			scoped(w)
			w.keys("shift+tab")
			golden(t, fmt.Sprintf("branch-%d", width), w.text())
			w.pickCommit()
			golden(t, fmt.Sprintf("commit-%d", width), w.text())
			w.keys("G", "v", "k", "enter")
			w.inScope(twoCommits)
			golden(t, fmt.Sprintf("commits-%d", width), w.text())
			if width > 50 && !strings.Contains(w.text(), "send → claude") {
				t.Errorf("%d: what is compared took the room of the agent", width)
			}
		})
	}
}

func TestScopePresses(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.clickOn("commits") // none are chosen: that is to be done first
		w.want("commits on feat/cart-total since main (6)")
		w.inScope(changes.Uncommitted{})
		w.keys("esc")
		w.clickOn("branch")
		w.inScope(changes.Branch{Base: "main"})
		w.clickOn("vs main")
		w.want("base branch (6)")
		w.keys("esc")
		w.clickOn("last turn")
		w.want("Waiting for the first turn")
		w.pickCommit()
		w.clickOn("8d0e4b7")
		w.want("commits on feat/cart-total")
		w.keys("esc")
		w.clickOn(" uncommitted")
		w.clickOn("commits")
		w.inScope(oneCommit)
	})
	in(t, 50, 40, nil, func(w *world) {
		scoped(w)
		w.clickOn("uncommitted")
		w.inScope(changes.Branch{Base: "main"})
		beside := func(s string) { x, y := w.at("· " + s); w.click(x+1, y) } // the dot is of the scope
		beside("main")
		w.want("base branch (6)")
		w.keys("esc")
		w.clickOn("branch")
		w.clickOn("last turn")
		w.inScope(changes.Uncommitted{})
		w.pickCommit()
		beside("1")
		w.want("commits (6)")
	})
}

// TestSamePlace keeps the file and the line one is at from scope to scope.
func TestSamePlace(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.toLine("SKU ==")
		w.keys("shift+tab")
		w.want("cart/cart.go")
		if c, _ := w.m.diff.Cursor(); !strings.Contains(w.m.lines.Rows[c.Row].Text, "SKU ==") {
			t.Errorf("the cursor is on %q", w.m.lines.Rows[c.Row].Text)
		}
	})
}

// TestLateScope drops what was read for a scope that was left.
func TestLateScope(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("shift+tab")
		w.wantNot("cart/cart.go", "Total adds")
		w.pass(patience)
		w.want("Loading changes…")
		w.read.answers <- changes.Update{Scope: changes.Uncommitted{}, State: &changes.State{Files: shop()}, Changed: true}
		w.settle()
		w.want("Loading changes…")
		w.read.answers <- changes.Update{State: &changes.State{}, Changed: true}
		w.settle()
		w.want("No changes since main", "Changes (0)")
	})
}

func TestStartScope(t *testing.T) {
	t.Parallel()
	start := func(s string) func(*Options) { return func(o *Options) { o.Settings.Start.Scope = s } }
	in(t, 170, 40, start(config.ScopeBranch), func(w *world) {
		w.inScope(changes.Branch{Base: "main"})
		w.wantNot("uncommitted ·")
	})
	in(t, 170, 40, start(config.ScopeLastTurn), func(w *world) {
		w.want("Waiting for the first turn")
		w.turn("t1", false)
		w.files(shop()...)
		w.want("cart/cart.go")
		w.inScope(changes.Since{Tree: "t1"})
	})
	in(t, 170, 40, func(o *Options) {
		start(config.ScopeBranch)(o)
		withRefs(func(r *refs) { r.base = "" })(o)
	}, func(w *world) {
		w.want("no branch to compare with: choose one")
		w.files(shop()...)
		w.want("cart/cart.go")
		w.inScope(changes.Uncommitted{})
	})
	// Leaving before the base is known stays so.
	in(t, 170, 40, func(o *Options) {
		start(config.ScopeBranch)(o)
		withRefs(func(r *refs) { r.wait = time.Second })(o)
	}, func(w *world) {
		w.keys("shift+tab", "shift+tab")
		w.pass(3 * time.Second)
		w.inScope(changes.Uncommitted{})
	})
}

func TestSavedBase(t *testing.T) {
	t.Parallel()
	saved := func(name string) func(*Options) { return withRefs(func(r *refs) { r.saved = name }) }
	in(t, 170, 40, saved("develop"), func(w *world) {
		w.keys("shift+tab")
		w.inScope(changes.Branch{Base: "develop"})
	})
	in(t, 170, 40, saved("was/here"), func(w *world) {
		w.wantNot("is gone")
		w.keys("shift+tab")
		w.inScope(changes.Branch{Base: "main"})
		w.want("was/here is gone: comparing with main")
	})
}

// TestLateBase does not take the lines from under a comment.
func TestLateBase(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, withRefs(func(r *refs) { r.wait = time.Second }), func(w *world) {
		w.files(shop()...)
		w.keys("shift+tab", "c")
		w.types("unfinished")
		w.pass(3 * time.Second)
		w.want("unfinished", "choose it again")
		w.inScope(changes.Uncommitted{})
		w.keys("shift+tab") // it does nothing in a comment
		w.inScope(changes.Uncommitted{})
		w.keys("enter", "shift+tab")
		w.inScope(changes.Branch{Base: "main"})
		w.wantTexts("unfinished")
	})
}

// TestSaveByPress keeps what is being written when a scope is pressed.
func TestSaveByPress(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.toLine("SKU ==")
		w.keys("c")
		w.types("half done")
		w.clickOn("branch")
		w.inScope(changes.Branch{Base: "main"})
		w.wantTexts("half done")
		w.want("half done")
	})
}

func TestNoDiff(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		keys   []string
		answer changes.Update
		want   []string
	}{
		{"branch", []string{"shift+tab"}, changes.Update{State: &changes.State{}}, []string{"No changes since main", "Changes (0)", "scope"}},
		{"commit", []string{"G", "enter"}, changes.Update{State: &changes.State{}}, []string{"This commit changes no files"}},
		{"commits", []string{"G", "v", "j", "enter"}, changes.Update{State: &changes.State{}}, []string{"These commits change no files"}},
		{"unborn", []string{"shift+tab"}, changes.Update{Err: git.ErrNoCommits}, []string{"No commits yet"}},
		{"failed", []string{"shift+tab"}, changes.Update{Err: errors.New("git merge-base: no commit in common")},
			[]string{"Could not read the changes", "no commit in common", "r try again", "B base branch"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in(t, 124, 20, nil, func(w *world) {
				w.files(shop()...)
				w.keys(tt.keys...)
				w.read.answers <- tt.answer
				w.settle()
				w.want(tt.want...)
				golden(t, "nodiff-"+tt.name, w.text())
				// It gets well by itself.
				w.read.answers <- changes.Update{State: &changes.State{Files: shop()}, Changed: true}
				w.settle()
				w.want("cart/cart.go")
			})
		})
	}
}

// TestCommentsOverScopes writes comments in three scopes and looks at them from
// the others.
func TestCommentsOverScopes(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			scoped(w)
			w.writes("SKU ==", "on a new line")
			w.writes("sum += it.Price", "on an old line") // deleted since the last commit
			w.keys("shift+tab")
			w.writes("before the branch", "on a line of the base")
			w.want("on a new line")
			w.wantNot("on an old line")
			w.pickCommit()
			w.writes("in one commit", "on a commit")
			w.wantNot("on a new line", "on a line of the base")
			w.want("●1")

			w.keys("C")
			w.want("Comments (4)", "in uncommitted ·", "in branch vs main ·")
			golden(t, fmt.Sprintf("comments-scopes-%d", width), w.text())
			w.wantNot("in commit 8d0e4b7")
			w.keys("esc")

			jump := func(says string, scope changes.Scope, key string) {
				t.Helper()
				w.toItem(says)
				w.keys(key)
				w.inScope(scope)
			}
			jump("on an old line", changes.Uncommitted{}, "enter")
			w.want("went to uncommitted")
			if c, _ := w.m.diff.Cursor(); c.Comment == "" {
				t.Error("the cursor is not on the comment")
			}
			jump("on a line of the base", changes.Branch{Base: "main"}, "e")
			if !w.m.writing() {
				t.Error("the comment is not open to be changed")
			}
			w.types("!")
			w.keys("enter")
			jump("on a commit", oneCommit, "enter")
			w.want("went to commit 8d0e4b7")

			// One that is not shown is deleted from where one is.
			w.toItem("on an old line")
			w.keys("d", "d", "esc")
			w.inScope(oneCommit)
			w.wantTexts("on a commit", "on a line of the base!", "on a new line")

			// The way out counts all, and a send has all, in any scope.
			w.pass(messageTime)
			w.keys("Q")
			w.want("drop 3 comments")
			w.keys("esc", "s")
			w.pass(messageTime)
			w.wantSent(claude.ID, []string{"on a new line", "on a line of the base!", "on a commit", "(commit 8d0e4b7)"})
			w.wantTexts()
			for range 3 {
				w.keys("shift+tab")
				w.wantNot("● 1", "● 2", "● 3", "─ comment · ")
			}
		})
	}
}

// toItem opens the list of comments with the cursor on the one that says s.
func (w *world) toItem(s string) {
	w.t.Helper()
	w.pass(messageTime)
	w.keys("C", "k", "k", "k", "k", "k", "k")
	for range 6 {
		if w.onItem(s) {
			return
		}
		w.keys("j")
	}
	w.t.Fatalf("no %q in the list:\n%s", s, w.text())
}

// onItem reports whether the cursor of the list is on the comment that says s.
func (w *world) onItem(s string) bool {
	p, ok := w.m.over.(*commentsPopup)
	if !ok {
		return false
	}
	i := p.pick()
	return i.Text == s && !i.send
}

// TestNotStaleByScope sends a comment on lines that another scope compares with,
// none of which are in the changes on the screen.
func TestNotStaleByScope(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.keys("shift+tab")
		w.writes("before the branch", "why did this go")
		w.clickOn(" uncommitted")
		w.keys("s")
		w.pass(messageTime)
		w.wantSent(claude.ID, []string{"why did this go", "cart/cart.go:24 (removed)", "-// before the branch"})
		if got := w.rex.got()[0].text; strings.Contains(got, "stale") || strings.Contains(got, "changed since") {
			t.Errorf("a comment was told as stale because of the scope:\n%s", got)
		}
	})
}

// TestReadNow tells which scopes a send reads, and what one that fails does.
func TestReadNow(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.writes("SKU ==", "one")
		w.keys("shift+tab")
		w.writes("before the branch", "two")
		w.pickCommit()
		w.writes("in one commit", "three")
		items := w.m.set.List(nil)
		views := func(items ...comment.Item) []comment.Scope {
			t.Helper()
			nows, err := w.m.readNow(t.Context(), items)
			if err != nil {
				t.Fatal(err)
			}
			var out []comment.Scope
			for _, n := range nows {
				out = append(out, n.View.Scope)
			}
			return out
		}
		of := func(says string) comment.Item {
			return items[slices.IndexFunc(items, func(i comment.Item) bool { return i.Text == says })]
		}
		if got := views(items...); !slices.Equal(got, []comment.Scope{comment.Uncommitted, comment.Branch}) {
			t.Errorf("read %v", got)
		}
		if got := views(of("three")); got != nil {
			t.Errorf("read %v for a comment on a commit", got)
		}
		// A base that is gone holds nothing up.
		w.read.mu.Lock()
		w.read.of[changes.Branch{Base: "main"}] = failsNow
		w.read.mu.Unlock()
		if got := views(items...); !slices.Equal(got, []comment.Scope{comment.Uncommitted}) {
			t.Errorf("read %v without the base", got)
		}
		w.read.mu.Lock()
		w.read.of[changes.Uncommitted{}] = failsNow
		w.read.mu.Unlock()
		if _, err := w.m.readNow(t.Context(), items); err == nil {
			t.Error("nothing could be read, and no error came of it")
		}
	})
}

// TestHeldInScope does what is pressed after the change of the scope in the new
// one.
func TestHeldInScope(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.take(keyPress("shift+tab"))
		w.take(keyPress("j"))
		w.take(keyPress("shift+tab"))
		w.take(keyPress("shift+tab"))
		w.settle()
		if len(w.m.held) > 0 {
			t.Errorf("%v are held", w.m.held)
		}
		w.inScope(changes.Uncommitted{})
		w.want("cart/cart.go")
	})
}

func TestScopeKeyGiven(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, func(o *Options) {
		m, ps := keymap.Bind([]keymap.Binding{{Table: keymap.Keys, Name: "scope-next", Keys: []string{"T"}}})
		if len(ps) > 0 {
			t.Fatal(ps)
		}
		o.Settings.Keys = m
	}, func(w *world) {
		scoped(w)
		w.want("T scope")
		w.send(tea.KeyPressMsg{Code: 'T', Text: "T"})
		w.inScope(changes.Branch{Base: "main"})
	})
}
