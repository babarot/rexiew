package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/lastturn"
	"github.com/babarot/rexiew/internal/turn"
)

// inTurn goes to the last turn, which began with this snapshot, and has it
// change these files.
func (w *world) inTurn(tree string, files ...changes.File) {
	w.t.Helper()
	w.turn(tree, false)
	s := changes.Since{Tree: git.Tree(tree)}
	w.has(s, reads(files...))
	w.clickOn("last turn")
	w.files(files...)
	w.inScope(s)
}

// TestNoTurn tells why there is no last turn, and goes on by itself once there
// is one.
func TestNoTurn(t *testing.T) {
	t.Parallel()
	last := func(k turn.Known) turn.Last { return turn.Last{Known: k} }
	for name, tt := range map[string]struct {
		u    lastturn.Update
		want []string
	}{
		"none yet":   {lastturn.Update{Here: lastturn.Somebody}, []string{"Waiting for the first turn", "What the agent changes in its next turn shows here."}},
		"no agent":   {lastturn.Update{Here: lastturn.Nobody}, []string{"No agent works here"}},
		"missed":     {lastturn.Update{Last: last(turn.Missed), Here: lastturn.Somebody}, []string{"The last turn started before rexiew could see it"}},
		"it is gone": {lastturn.Update{Last: last(turn.Missed), Here: lastturn.Nobody}, []string{"The last turn started before rexiew could see it"}},
		"no answer":  {lastturn.Update{Err: errors.New("rex: no server")}, []string{"Cannot follow the agents", "rex: no server", "rexiew keeps trying by itself."}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in(t, 124, 20, nil, func(w *world) {
				w.files(shop()...)
				w.clickOn("last turn")
				w.tells(tt.u)
				w.want(append(tt.want, "Changes (0)")...)
				w.wantNot("all files")
				w.wantNot("Total adds", "c comment")
				w.turn("t1", true)
				w.inScope(changes.Since{Tree: "t1"})
				w.files(shop()[0])
				w.want("README.md", "Changes (1)")
			})
		})
	}
	in(t, 124, 20, func(o *Options) { o.Turns, o.Agents, o.NoAgents = nil, nil, errors.New("not in Rex") }, func(w *world) {
		w.files(shop()...)
		w.clickOn("last turn")
		w.want("The last turn is not known here", "not in Rex", "Changes (0)")
	})
}

// TestTurnChangedNothing is not that there was no turn.
func TestTurnChangedNothing(t *testing.T) {
	t.Parallel()
	in(t, 124, 20, nil, func(w *world) {
		w.files(shop()...)
		w.inTurn("t1")
		w.want("The last turn changed no files", "Changes (0)")
	})
}

// TestTurnGone tells that git removed the snapshot, and goes to the next turn by
// itself.
func TestTurnGone(t *testing.T) {
	t.Parallel()
	in(t, 124, 20, nil, func(w *world) {
		w.files(shop()...)
		w.turn("t1", false)
		w.clickOn("last turn")
		w.read.answers <- changes.Update{Scope: changes.Since{Tree: "t1"}, Err: git.ErrTreeGone}
		w.settle()
		w.want("How the files were before this turn is lost", "Git has removed the snapshot of it")
		w.wantNot("Could not read the changes")
		w.turn("t2", true)
		w.inScope(changes.Since{Tree: "t2"})
	})
}

// TestNewTurn leaves the files that are on the screen when the next turn begins,
// tells of it, and goes there when asked.
func TestNewTurn(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.inTurn("t1", shop()...)
		w.toLine("Remove(sku string)")
		w.keys("c")
		w.types("half a word")
		before := w.m.diff.Place()
		w.turn("t2", true)
		w.inScope(changes.Since{Tree: "t1"})
		if !w.m.writing() || !reflect.DeepEqual(w.m.diff.Place(), before) {
			t.Error("the next turn took away what the user was at")
		}
		w.keys("enter")
		w.pass(messageTime)
		w.want("● new turn", "half a word")
		w.keys("r")
		w.inScope(changes.Since{Tree: "t2"})
		w.files(shop()[0], shop()[1])
		w.want("Changes (2)", "half a word") // its line is in the file as it is now
		w.wantNot("new turn")
	})
	// A press on the mark does the same, and so does going away and back.
	for _, how := range []func(w *world){
		func(w *world) { w.clickOn("new turn") },
		func(w *world) { w.clickOn(" uncommitted"); w.clickOn("last turn") },
	} {
		in(t, 170, 40, nil, func(w *world) {
			w.files(shop()...)
			w.inTurn("t1", shop()...)
			w.turn("t2", true)
			how(w)
			w.inScope(changes.Since{Tree: "t2"})
		})
	}
}

// TestCommentOfAnOlderTurn keeps a comment on a line that a turn deleted when
// another turn is shown. It is not stale by that: the turn it was written in
// still tells.
func TestCommentOfAnOlderTurn(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.inTurn("t1", changed("cart/cart.go", head+branchCart, newCart))
		w.writes("before the branch", "why did this go")
		w.has(changes.Since{Tree: "t2"}, reads(shop()[0]))
		w.turn("t2", false)
		w.keys("r")
		w.files(shop()[0])
		w.wantNot("why did this go")
		w.keys("C")
		w.want("in an earlier turn ·", "why did this go")
		w.wantNot("stale", "not looked at")
		w.read.mu.Lock()
		w.read.first = nil
		w.read.mu.Unlock()
		w.keys("enter")
		w.inScope(changes.Since{Tree: "t1"})
		w.files(changed("cart/cart.go", head+branchCart, newCart))
		w.want("went to an earlier turn", "why did this go")
		w.pass(messageTime)
		w.want("● new turn")

		w.keys("s")
		w.wantSent(claude.ID, []string{"why did this go", "(removed)"})
		if got := w.rex.got()[0].text; strings.Contains(got, "stale") || strings.Contains(got, "changed since") {
			t.Errorf("it was told as stale:\n%s", got)
		}
	})
}

// TestTurnBesideFiles goes on to the next turn at once while all files are shown,
// where nobody reads it.
func TestTurnBesideFiles(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.inTurn("t1", shop()...)
		w.keys("2")
		w.turn("t2", true)
		w.wantNot("new turn")
		w.inScope(changes.Since{Tree: "t2"})
		w.want("Files (4)")
		w.read.answers <- changes.Update{Scope: changes.Since{Tree: "t2"}, State: &changes.State{Files: shop()[:1]}, Changed: true}
		w.settle()
		w.keys("1")
		w.want("Changes (1)", "README.md")
		if w.m.seen() != (comment.View{Scope: comment.LastTurn, From: "t2"}) {
			t.Errorf("the changes are of %+v", w.m.seen())
		}
	})
}

// TestEarlierTurn has the turn of an earlier run on the screen, after which
// others may have changed something, and tells that for as long as it is there.
func TestEarlierTurn(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		wide int
		ago  time.Duration
		want string
	}{
		{170, time.Hour, "All since an earlier turn began (15:04), with what changed while rexiew could not see it"},
		{124, 30 * time.Hour, "All since an earlier turn began (Jan 2 15:04), with what changed while rexiew could not see it"},
		{124, 0, "All since an earlier turn began, with what changed while rexiew could not see it"},
		{50, time.Hour, "Since earlier turn (15:04), some of it unseen"},
		{50, 300 * time.Hour, "Since earlier turn (Jan 2), some of it unseen"},
		{50, 0, "Since earlier turn, some of it unseen"},
	} {
		in(t, tt.wide, 30, nil, func(w *world) {
			var began time.Time
			if tt.ago > 0 {
				began = time.Now().Add(-tt.ago)
			}
			words := strings.NewReplacer("Jan 2", began.Local().Format("Jan 2"), "15:04", began.Local().Format("15:04")).Replace(tt.want)
			u := lastturn.Update{Last: turn.Last{Known: turn.Ready, Tree: "t1"}, Began: began, Earlier: true, Here: lastturn.Somebody}
			w.files(shop()...)
			w.tells(u)
			w.wantNot(words)
			w.has(changes.Since{Tree: "t1"}, reads(shop()...))
			for w.m.view.Scope != comment.LastTurn {
				w.keys("shift+tab")
			}
			w.files(shop()...)
			w.want(words)
			w.keys("S")
			w.pass(time.Second)
			w.want(words)
			w.keys("esc")
			w.keys("2")
			w.wantNot(words)
			w.keys("1")
			w.want(words)
			w.has(changes.Since{Tree: "t2"}, reads(shop()[0]))
			w.turn("t2", true)
			w.want(words, "● new turn")
			// Another one that is in doubt does not take the row from this one.
			next := u
			next.Tree, next.Began = "t2", time.Time{}
			w.tells(next)
			w.want(words, "● new turn")
			w.turn("t2", true)
			w.keys("r")
			w.files(shop()[0])
			w.wantNot(words)
			// The same snapshot without a doubt is the last turn after all.
			u.Tree = "t2"
			w.tells(u)
			w.want(words)
			w.turn("t2", false)
			w.wantNot(words)
		})
	}
}

// TestFollowedWithoutTurn has a file change while there is no last turn to show,
// when no changes are read for the screen. The list still tells where a comment
// is now, and the agent gets it there.
func TestFollowedWithoutTurn(t *testing.T) {
	t.Parallel()
	for name, do := range map[string]func(w *world){
		"listed": func(w *world) { w.keys("C"); w.want("▎ 39 ", "use slices"); w.wantNot("stale") },
		"sent":   func(w *world) { w.keys("s"); w.wantSent(claude.ID, []string{"cart/cart.go:39\n", "use slices"}) },
	} {
		in(t, 170, 40, nil, func(w *world) {
			w.files(shop()...)
			w.writes("Remove(sku string)", "use slices")
			w.clickOn("last turn")
			w.keys("C")
			w.want("▎ 38 ")
			w.keys("esc")
			files := shop()
			files[1] = changed("cart/cart.go", oldCart, "// a new line\n"+newCart)
			w.now(files...)
			w.pass(time.Minute)
			if !w.m.noTurn() {
				t.Fatalf("%s: there is a turn", name)
			}
			do(w)
		})
	}
}
