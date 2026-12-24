package tui

import (
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/changes"
)

// shown is what the terminal shows, which is not always what is to be acted on.
func (w *world) shown() string { return ansi.Strip(w.m.View().Content) }

func (w *world) current() string { return ansi.Strip(w.m.screen().String()) }

// TestNoFlash has the terminal go from one scope to the next at once, and shows
// nothing of one with the name of the other in between.
func TestNoFlash(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			before := w.shown()
			w.wait = patience / 4 // for the text of the file
			w.keys("shift+tab")
			w.inScope(changes.Branch{Base: "main"})
			if w.shown() != before {
				t.Errorf("%d: the screen changed before anything was read:\n%s", width, w.shown())
			}
			w.pass(patience / 4)
			w.read.answers <- changes.Update{Scope: changes.Branch{Base: "main"},
				State: &changes.State{Files: []changes.File{changed("cart/price.go", "", "package cart\n// price\n")}}, Changed: true}
			w.settle()
			if w.shown() != before {
				t.Errorf("%d: the screen changed before the file was read:\n%s", width, w.shown())
			}
			w.pass(patience / 4)
			w.want("// price")
			if w.shown() != w.current() {
				t.Errorf("%d: what was read is not shown:\n%s", width, w.shown())
			}
		})
	}
}

// TestSlowScope tells of the next scope when it takes its time, even when the
// scope is changed all the while.
func TestSlowScope(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		before := w.shown()
		w.keys("shift+tab")
		w.pass(patience - time.Millisecond)
		if w.shown() != before {
			t.Errorf("the screen changed too soon:\n%s", w.shown())
		}
		w.pass(time.Millisecond)
		w.want("Loading changes…")
		if w.shown() != w.current() {
			t.Errorf("the screen does not tell of the wait:\n%s", w.shown())
		}
	})
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.turn("t1", false)
		before := w.shown()
		for range 5 {
			w.keys("shift+tab")
			w.pass(patience / 5)
		}
		if w.shown() == before {
			t.Error("the screen stays for as long as the scope is changed")
		}
	})
}

// TestSteadyEnds shows at once what another key does.
func TestSteadyEnds(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.shown()
		w.keys("shift+tab", "2")
		if w.shown() != w.current() {
			t.Errorf("what the key did is not shown:\n%s", w.shown())
		}
	})
}
