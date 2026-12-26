package tui

import (
	"reflect"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/config"
)

// TestOneSheet has every field of a sheet be the one that the model gives by its
// name. One of the same name nearer to the model would be taken in its place, and
// that compiles.
func TestOneSheet(t *testing.T) {
	t.Parallel()
	m := reflect.TypeFor[model]()
	desk, _ := m.FieldByName("sheet")
	for _, f := range reflect.VisibleFields(reflect.TypeFor[sheet]()) {
		got, ok := m.FieldByName(f.Name)
		want := append(append([]int{}, desk.Index...), f.Index...)
		if !ok || !reflect.DeepEqual(got.Index, want) {
			t.Errorf("%s of the model is not that of its sheet", f.Name)
		}
	}
}

// TestBothTabsLookTheSame changes how the diff is shown in one tab, and finds it
// so in the other.
func TestBothTabsLookTheSame(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.whole(shop()...)
		w.files(shop()...)
		same := func(what string) {
			t.Helper()
			a, b := w.m.diff.Settings(), w.m.away.diff.Settings()
			if a != b {
				t.Errorf("%s: %+v in one tab and %+v in the other", what, a, b)
			}
		}
		was := w.m.diff.Settings()
		w.keys("w")
		same("wrap by its key")
		w.keys("2", "|")
		same("the split by its key")
		if now := w.m.diff.Settings(); now.Wrap == was.Wrap || now.View == was.View {
			t.Errorf("the keys changed %+v to %+v", was, now)
		}
		before := w.m.settings.Settings
		w.m.settings.Diff.Signs = !before.Diff.Signs
		w.m.settings.Diff.ScrollOff = before.Diff.ScrollOff + 1
		w.m.settings.Diff.View = config.ViewUnified
		w.m.settle(before, true)
		same("the config file")
	})
}

// TestOpenInBothTabs opens a comment that was sent in one tab, and folds it in the
// other.
func TestOpenInBothTabs(t *testing.T) {
	t.Parallel()
	const folded = "→ sent"
	in(t, 170, 44, nil, func(w *world) {
		w.whole(shop()...)
		w.files(shop()...)
		w.sends("sum := 0")
		w.toLine("sum := 0")
		w.want(folded)
		w.keys("j", "enter")
		w.want("enter fold")
		w.wantNot(folded)
		w.keys("2")
		w.want("sent 1")
		w.wantNot(folded)
		w.toLine("sum := 0")
		w.keys("j", "enter")
		w.want(folded)
		w.keys("1")
		w.want(folded)
	})
}

// TestScopeChangesBesideFiles has the changes be of another scope while Files is on
// the screen. The lines of the scope before are not there on the way back, however
// long the new ones take.
func TestScopeChangesBesideFiles(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.whole(shop()...)
		w.files(shop()...)
		w.inTurn("t1", changed("only.go", "a\n", "of the first turn\n"))
		w.want("of the first turn")
		w.keys("2")
		w.turn("t2", true)
		w.inScope(changes.Since{Tree: "t2"})
		w.take(keyPress("1"))
		w.wantNot("of the first turn")
		w.settle()
		w.wantNot("of the first turn")
	})
}

// TestWritingBesideTheTurn writes in Files while the next turn begins. What is
// written stays, and is of the file it was begun on.
func TestWritingBesideTheTurn(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.whole(shop()...)
		w.files(shop()...)
		w.inTurn("t1", shop()...)
		w.keys("2")
		w.toLine("sum := 0")
		path := w.m.shown.Path
		w.keys("c")
		w.types("half")
		w.turn("t2", true)
		w.inScope(changes.Since{Tree: "t2"})
		if w.m.writer() != w.m.sheet {
			t.Fatal("what is written is not on the screen any more")
		}
		w.types(" and half")
		w.keys("enter")
		w.wantTexts("half and half")
		if got := w.m.set.List(nil)[0].Place.Path; got != path {
			t.Errorf("the comment is on %s, and was written on %s", got, path)
		}
	})
}

// TestDragEndsWithItsTab goes to the other tab with the button of the mouse down.
// Nothing is chosen on the way back.
func TestDragEndsWithItsTab(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.whole(shop()...)
		w.files(shop()...)
		x, y := w.at("sum := 0")
		w.press(x, y)
		w.dragTo(x+6, y)
		w.keys("2")
		w.dragTo(x+6, y+3)
		w.send(tea.MouseReleaseMsg{X: x + 6, Y: y + 3, Button: tea.MouseLeft})
		if len(w.copied) > 0 {
			t.Errorf("%q is copied", w.copied)
		}
		w.keys("1")
		if _, ok := w.m.diff.Chosen(); ok && w.m.diff.ClearChoice() {
			t.Error("lines are chosen")
		}
		if s, lost := w.m.diff.Picked(); s != "" || lost {
			t.Errorf("%q is chosen", s)
		}
	})
}

// TestAnswersForALeftTab leaves a tab with the text and the colors of a file on their way.
// They are for nobody then, whatever the other tab waits for.
func TestAnswersForALeftTab(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.whole(shop()...)
		w.files(shop()...)
		s := w.m.sheet
		old, lines := s.shown, s.lines
		w.wait = time.Second
		w.keys("f")
		n, next := s.asked.n, s.chosen
		w.keys("2")
		w.take(textMsg{s, n, next, prepared{text: textOf(next)}})
		w.take(colorsMsg{s, n, next, &changes.Colors{}})
		if s.shown != old || s.lines != lines {
			t.Errorf("%s came on the screen of the other tab", s.shown.Path)
		}
		// The numbers of two sheets can be the same.
		here, lines := w.m.shown, w.m.lines
		w.take(textMsg{w.m.sheet, w.m.asked.n, next, prepared{text: textOf(next)}})
		w.take(colorsMsg{w.m.sheet, w.m.asked.n, next, nil})
		if w.m.shown != here || w.m.lines != lines {
			t.Error("the lines of a file that nobody chose are shown")
		}
	})
}

// TestSizeOfBothTabs has the pane of the tab one comes back to be as large as the
// screen is now, before its file is put there.
func TestSizeOfBothTabs(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.whole(shop()...)
		w.files(shop()...)
		w.keys("2")
		w.send(tea.WindowSizeMsg{Width: 60, Height: 30})
		w.m.onChanges(func() {
			if n := len(w.m.diff.View().Lines); n >= 30 {
				t.Errorf("the pane of the other tab has %d rows on a screen of 30", n)
			}
		})
	})
}

// TestTabGoesByItself has the tab change without a key or a press, as on the way to
// a comment, while the user is at something in the one that is left. What is
// written is kept, and a drag is over.
func TestTabGoesByItself(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.whole(shop()...)
		w.files(shop()...)
		goes := func() { w.run(w.m.toTab(filesTab)); w.settle() }
		w.toLine("sum := 0")
		w.keys("c")
		w.types("half a word")
		goes()
		if w.m.writing() {
			t.Error("it is written where nobody sees it")
		}
		w.wantTexts("half a word")
		w.keys("1")
		x, y := w.at("sum := 0")
		w.press(x, y)
		w.dragTo(x+6, y)
		goes()
		if w.m.drag != nil {
			t.Error("the drag goes on")
		}
		w.keys("1")
		if s, lost := w.m.diff.Picked(); s != "" || lost {
			t.Errorf("%q is chosen", s)
		}
	})
}
