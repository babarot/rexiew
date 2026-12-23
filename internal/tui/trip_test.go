package tui

import (
	"slices"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/changes"
)

// TestTripIsLeft leaves the way to a comment for something else. Nothing of it is
// left then: it would take one away later on, or hold the keys.
func TestTripIsLeft(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(w *world){
		"another tab":  func(w *world) { w.keys("2") },
		"the PR":       func(w *world) { w.keys("3") },
		"another view": func(w *world) { w.keys("shift+tab") },
		"a comment":    func(w *world) { w.keys("c") },
		"a place":      func(w *world) { w.run(w.m.goPlace(spot{"LICENSE", 3})) },
	} {
		for _, stage := range []stage{reading, opening, arriving} {
			t.Run(name, func(t *testing.T) {
				in(t, 170, 40, nil, func(w *world) {
					w.openPR(shopPR())
					w.keys("1")
					w.writes("sum := 0", "mine")
					w.toLine("it.Price * it.Qty")
					// It would wait for longer than this test does.
					w.m.unplaced, w.m.running = stage == reading, stage == reading
					w.m.begin(trip{stage: stage, spot: spot{path: "go.mod"}, id: w.m.set.List(nil)[0].ID})
					leave(w)
					w.settle()
					if w.m.trip.id != "" {
						t.Errorf("one is still on the way to the comment: %+v", w.m.trip)
					}
				})
			})
		}
	}
}

// TestNothingToArriveAt has the changes go away while the file of a comment is on its
// way to the screen. The comment is not gone to when they come back.
func TestNothingToArriveAt(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("sum := 0", "mine")
		w.keys("f")
		w.wait = time.Second
		others := slices.DeleteFunc(shop(), func(f changes.File) bool { return f.Path == "cart/cart.go" })
		w.files(append(others, changed("cart/cart.go", oldCart, "// one more\n"+newCart))...)
		w.keys("C", "enter")
		if w.m.trip.stage != arriving {
			t.Fatalf("the file is there: %+v", w.m.trip)
		}
		w.files()
		w.pass(time.Second)
		if w.m.trip.stage != nowhere {
			t.Errorf("one is still on the way: %+v", w.m.trip)
		}
	})
}

// TestLeftWhileTheLineIsLookedFor goes to Changes while the line of a thread is
// looked for, and stays on the line one was on there.
func TestLeftWhileTheLineIsLookedFor(t *testing.T) {
	in(t, 170, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.keys("1")
		w.toLine("func (c *Cart) Total")
		at := w.m.here()
		w.keys("3")
		w.toThread("cart.go:31")
		w.wait = 200 * time.Millisecond
		w.keys("enter")
		if w.m.trip.stage != tracing {
			t.Fatal("the line is not looked for")
		}
		w.keys("1")
		for range 5 {
			w.pass(time.Second)
		}
		if got := w.m.here(); got != at {
			t.Errorf("the cursor went to %+v, and was on %+v", got, at)
		}
	})
}

// TestKeysAfterAThread types on after going to the line of a thread, faster than it
// is found. The keys are for the file.
func TestKeysAfterAThread(t *testing.T) {
	in(t, 170, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.keys("2", "3")
		w.toThread("cart.go:31")
		w.wait = 200 * time.Millisecond
		w.keys("enter", ":", "3", "enter")
		if w.m.trip.stage != tracing {
			t.Fatal("the line is not looked for")
		}
		for range 5 {
			w.pass(time.Second)
		}
		w.atLine("cart/cart.go", 3)
	})
}

// TestPressOnTheWayToAFile presses the mouse while Files looks for the file of a
// thread. It is still told that the file is not there.
func TestPressOnTheWayToAFile(t *testing.T) {
	in(t, 170, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.toThread("go.mod")
		w.files(shop()[0])
		w.disk.set(func() { delete(w.disk.files, "go.mod") })
		w.keys("2")
		w.settle()
		w.keys("3")
		w.wait = 200 * time.Millisecond
		w.keys("enter")
		if !w.m.trip.looksFor() {
			t.Fatalf("the file is not looked for: %+v", w.m.trip)
		}
		w.click(5, 5)
		for range 5 {
			w.pass(200 * time.Millisecond)
		}
		w.want("go.mod is not there any more: Files stays where it was")
	})
}
