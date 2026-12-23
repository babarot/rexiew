package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func mouseTo(x, y int) tea.Msg { return tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft} }

func mouseDown(x, y int) tea.Msg { return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft} }

func mouseUp(x, y int) tea.Msg { return tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft} }

func (w *world) wantCopied(want ...string) {
	w.t.Helper()
	if !slices.Equal(w.copied, want) {
		w.t.Fatalf("copied are %q, want %q", w.copied, want)
	}
}

func TestDragCopies(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		x, y := w.at("sum := 0")
		w.send(mouseDown(x, y), mouseTo(x+2, y+1), mouseTo(x+2, y), mouseUp(x+2, y))
		w.want("copied 3 chars")
		w.wantNot("+ comment")
		w.wantCopied("sum")

		// At once another one, which is no double click.
		w.send(mouseDown(x, y), mouseTo(x+7, y), mouseUp(x+7, y))
		w.want("copied 8 chars")
		if w.m.writing() {
			t.Fatal("two drags write a comment")
		}
		w.pass(time.Second)
		w.click(x, y)
		w.want("+ comment")
		w.wantCopied("sum", "sum := 0")

		// Escape drops it, and so does a popup.
		w.pass(time.Second)
		for _, k := range []string{"esc", "?"} {
			w.send(mouseDown(x, y), mouseTo(x+7, y))
			w.keys(k)
			w.send(mouseTo(x+3, y), mouseUp(x+3, y))
			w.keys("esc", "esc")
		}
		w.wantCopied("sum", "sum := 0")

		// So does what tells of a release that got lost.
		for _, msg := range []tea.Msg{
			tea.WindowSizeMsg{Width: 171, Height: 40},
			tea.MouseMotionMsg{X: x + 7, Y: y, Button: tea.MouseNone},
			tea.PasteMsg{Content: "words"},
		} {
			w.send(mouseDown(x, y), mouseTo(x+7, y), msg, mouseUp(x+7, y))
			if w.m.drag != nil {
				t.Errorf("%T: the text is still held", msg)
			}
			w.pass(time.Second)
		}
		w.wantCopied("sum", "sum := 0")

		// While a comment is written it only leaves that.
		w.pass(time.Second)
		w.keys("c")
		w.types("words")
		bx, by := w.at("words")
		w.send(mouseDown(bx, by), mouseTo(bx+3, by), mouseUp(bx+3, by))
		w.wantCopied("sum", "sum := 0")
		w.keys("esc")
	})
	in(t, 60, 40, nil, func(w *world) {
		w.files(shop()...)
		x, y := w.at("sum := 0")
		w.send(mouseDown(x, y), mouseTo(x+2, y), mouseUp(x+2, y))
		w.wantCopied()
	})
}

// TestDragPastTheEdge goes on by itself, and with the wheel.
func TestDragPastTheEdge(t *testing.T) {
	in(t, 170, 20, nil, func(w *world) {
		w.files(changed("a.txt", "", numbered("new", 100)))
		x, y := w.at("new 5")
		w.send(mouseDown(x, y), mouseTo(x+4, 19))
		w.pass(10 * dragGap)
		w.send(tea.MouseWheelMsg{X: x, Y: 10, Button: tea.MouseWheelDown}, mouseTo(x, 10), mouseUp(x, 10))
		if len(w.copied) != 1 || !strings.HasPrefix(w.copied[0], "new 5\nnew 6\n") || strings.Count(w.copied[0], "\n") < 10 {
			t.Errorf("copied are %q", w.copied)
		}
	})
}

// TestDragReread tells when what was chosen is not there any more.
func TestDragReread(t *testing.T) {
	in(t, 170, 20, nil, func(w *world) {
		w.files(changed("a.txt", "", numbered("new", 9)))
		x, y := w.at("new 5")
		w.send(mouseDown(x, y), mouseTo(x+4, y+1))
		w.files(changed("a.txt", "", "first\n"+numbered("new", 9)))
		w.send(mouseUp(x+4, y+1))
		w.wantCopied("new 5\nnew 6")
		_, y = w.at("new 5")
		w.send(mouseDown(x, y), mouseTo(x+4, y+1))
		w.files(changed("a.txt", "", "first\n"+numbered("other", 9)))
		w.send(mouseUp(x+4, y+1))
		w.want("not copied: the text has changed")
		w.wantCopied("new 5\nnew 6")
	})
}

func TestDragCopiesText(t *testing.T) {
	in(t, 170, 50, startRendered, func(w *world) {
		renderedShop(w)
		x, y := w.at("Start it")
		w.send(mouseDown(x, y), mouseTo(x+500, y), mouseUp(x+500, y))
		w.wantCopied("Start it in the folder of the shop. Then press any key, or q to leave. 日本語の説明もここに書いてあります。")
	})
	in(t, 170, 50, nil, func(w *world) {
		pr := shopPR()
		pr.Body = messageOf("One " + strings.Repeat("and more ", 30) + "end.\n\n- a list\n\n> quoted\n")
		w.openPR(pr)
		x, y := w.at("One and")
		_, to := w.at("quoted")
		w.send(mouseDown(x, y), mouseTo(x+50, to), mouseUp(x+50, to))
		w.wantCopied("One " + strings.Repeat("and more ", 30) + "end.\n\n• a list\n\nquoted")
		w.want("copied 296 chars")

		w.clickOn("cart.go:31 ren")
		x, y = w.at("for _, it")
		w.send(mouseDown(x, y), mouseTo(x+50, y+1), mouseUp(x+50, y+1))
		if got := w.copied[1]; got != "for _, it := range c.items {\n        sum += it.Price * it.Qty" {
			t.Errorf("code is %q", got)
		}
	})
}

func TestWheelSideways(t *testing.T) {
	long := strings.Repeat("0123456789", 40) + "\n"
	in(t, 170, 20, func(o *Options) { o.Settings.Diff.Wrap = false }, func(w *world) {
		w.files(changed("a.txt", "", long+numbered("new", 100)))
		x, y := w.at("0123")
		wheel := func(b tea.MouseButton, mod tea.KeyMod) {
			w.send(tea.MouseWheelMsg{X: x, Y: y, Button: b, Mod: mod})
		}
		starts := func(want string) {
			t.Helper()
			if row := []rune(strings.Split(w.text(), "\n")[y]); string(row[x:x+4]) != want {
				t.Fatalf("the line starts with %q, want %q", string(row[x:x+4]), want)
			}
		}
		wheel(tea.MouseWheelDown, tea.ModShift)
		starts("8901")
		wheel(tea.MouseWheelRight, 0)
		starts("6789")
		wheel(tea.MouseWheelLeft, 0)
		wheel(tea.MouseWheelUp, tea.ModShift)
		wheel(tea.MouseWheelUp, tea.ModShift)
		starts("0123")
		wheel(tea.MouseWheelDown, 0)
		w.wantNot("0123")

		// Behind a popup nothing moves.
		w.keys("g", "?")
		before := w.text()
		if wheel(tea.MouseWheelRight, 0); w.text() != before {
			t.Error("the lines move behind a popup")
		}
		w.keys("esc")

		// Lines that wrap have nothing at the side.
		w.keys("w", "g")
		w.send(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp}, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp})
		before = w.text()
		if wheel(tea.MouseWheelRight, 0); w.text() != before {
			t.Error("the wheel to the side moves lines that wrap")
		}
		if wheel(tea.MouseWheelDown, tea.ModShift); w.text() == before {
			t.Error("the wheel with shift does nothing")
		}
	})
}
