package tui

import (
	"image/color"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

func TestKeyNames(t *testing.T) {
	for _, tt := range []struct {
		key  tea.Key
		want []string
	}{
		{tea.Key{Code: 'a', Text: "a"}, []string{"a"}},
		{tea.Key{Code: 'a', ShiftedCode: 'A', Text: "A", Mod: tea.ModShift}, []string{"A"}},
		{tea.Key{Code: ' ', Text: " "}, []string{"space"}},
		{tea.Key{Code: '/', ShiftedCode: '?', Text: "?", Mod: tea.ModShift}, []string{"?"}},
		{tea.Key{Code: '/', ShiftedCode: '?', Mod: tea.ModShift}, []string{"?"}},
		{tea.Key{Code: tea.KeyTab, Mod: tea.ModShift}, []string{"shift+tab"}},
		{tea.Key{Code: 'c', Mod: tea.ModCtrl}, []string{"ctrl+c"}},
		{tea.Key{Code: tea.KeyExtended, Text: "jj k"}, []string{"j", "j", "space", "k"}},
		{tea.Key{Code: tea.KeyExtended, Text: "esc"}, []string{"e", "s", "c"}},
	} {
		if got := keyNames(tt.key); !slices.Equal(got, tt.want) {
			t.Errorf("%+v is %q, want %q", tt.key, got, tt.want)
		}
	}
}

func TestFocus(t *testing.T) {
	t.Parallel()
	for _, position := range []string{config.PositionRight, config.PositionLeft, config.PositionTop, config.PositionBottom} {
		for _, frame := range []string{config.FrameRounded, config.FrameNone} {
			in(t, 170, 40, func(o *Options) { o.Settings.FileList.Position, o.Settings.Panes.Frame = position, frame }, func(w *world) {
				w.files(shop()...)
				w.want("tab list pane")
				w.keys("tab")
				w.want("tab diff pane", "enter diff")
				at := w.m.diffRow()
				w.keys("]", "v", "k")
				w.want("←→ fold")
				if got := w.m.diffRow(); got != at {
					t.Errorf("a key in the list moved the cursor of the diff from row %d to %d", at, got)
				}
				w.clickOn("cart/cart.go  +") // its title
				w.want("tab list pane")
				w.clickOn("Changes (")
				w.want("tab diff pane")
				w.clickOn("func (c *Cart) Total")
				w.want("tab list pane")
				w.clickOn("tab list")
				w.want("tab diff pane")

				gap := w.m.layout().gap
				w.click(gap.x+gap.w/2, gap.y+gap.h/2)
				w.want("tab diff pane")

				w.keys("z") // nothing is left to go to
				w.wantNot("Changes (", "list pane", "diff pane")
				w.keys("tab", "j")
				w.keys("z")
				w.want("Changes (", "tab list pane")
				// The list has no pane on a narrow screen, so the keys go to
				// the diff.
				w.keys("tab")
				w.send(tea.WindowSizeMsg{Width: 60, Height: 40})
				before := w.cursorLine()
				w.keys("k")
				if w.cursorLine() == before {
					t.Error("k does not move the diff on a narrow screen")
				}
			})
		}
	}
}

func TestListPlaces(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		for _, want := range []area{{0, 33, 170, 6}, {0, 1, 37, 38}, {0, 1, 170, 6}, {133, 1, 37, 38}} {
			w.keys("p")
			if got := w.m.layout().list; got != want {
				t.Errorf("the list is at %+v, want %+v", got, want)
			}
		}
	})
}

func TestResizeList(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		width := func() int { return w.m.layout().list.w }
		w.keys("<")
		if width() != 41 || w.store.columns != 41 {
			t.Errorf("< makes it %d wide and keeps %d", width(), w.store.columns)
		}
		w.keys(">", ">")
		if width() != 33 || w.store.columns != 33 {
			t.Errorf("> makes it %d wide and keeps %d", width(), w.store.columns)
		}

		gap := w.m.layout().gap
		w.send(tea.MouseClickMsg{X: gap.x, Y: 20, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: 120, Y: 3, Button: tea.MouseLeft})
		if width() != 49 || w.store.columns != 33 {
			t.Errorf("while it is dragged it is %d wide, and %d is kept", width(), w.store.columns)
		}
		for i, l := range w.m.screen().lines[2:38] {
			lit := 0
			for _, r := range l.Runs() {
				if r.Text.String() == "│" && r.Ink == w.m.theme.Plain.Frame {
					lit++
				}
			}
			if lit != 3 { // the left one has the focus
				t.Fatalf("%d edges are lit in row %d while the gap is dragged", lit, i)
			}
		}
		w.send(tea.MouseReleaseMsg{X: 120, Y: 3}, tea.MouseMotionMsg{X: 90, Y: 3})
		if width() != 49 || w.store.columns != 49 {
			t.Errorf("after the drag it is %d wide, and %d is kept", width(), w.store.columns)
		}
		// It cannot be dragged out of the screen.
		for _, x := range []int{-5, 0, 169, 300} {
			w.send(tea.MouseClickMsg{X: w.m.layout().gap.x, Y: 20, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: x, Y: 3, Button: tea.MouseLeft}, tea.MouseReleaseMsg{})
			if n := width(); n < 25 || n > 102 {
				t.Errorf("dragged to %d it is %d wide", x, n)
			}
		}

		w.keys("p", "<")
		if h := w.m.layout().list.h; h != 8 || w.store.rows != 8 {
			t.Errorf("< makes it %d high and keeps %d", h, w.store.rows)
		}
		w.send(tea.MouseClickMsg{X: 9, Y: w.m.layout().gap.y, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: 9, Y: 25, Button: tea.MouseLeft}, tea.MouseReleaseMsg{})
		if h := w.m.layout().list.h; h != 13 || w.store.rows != 13 {
			t.Errorf("dragged it is %d high and keeps %d", h, w.store.rows)
		}
	})
}

// TestKeptSize starts with the size from the last time, before that of the
// settings.
func TestKeptSize(t *testing.T) {
	in(t, 170, 40, func(o *Options) { o.Settings.FileList.Width = 30 }, func(w *world) {
		if n := w.m.layout().list.w; n != 30 {
			t.Errorf("the list is %d wide", n)
		}
	})
	in(t, 170, 40, func(o *Options) { o.Settings.FileList.Width, o.Kept.ListWidth = 30, 50 }, func(w *world) {
		if n := w.m.layout().list.w; n != 50 {
			t.Errorf("the list is %d wide", n)
		}
		// Nothing is written when nothing changed.
		if err := w.m.size.flush(); err != nil || w.store.columns != 0 {
			t.Errorf("the width %d was written, %v", w.store.columns, err)
		}
	})
}

func TestSaveFails(t *testing.T) {
	in(t, 170, 30, nil, func(w *world) {
		w.files(shop()...)
		w.store.fail = true
		w.keys("<")
		w.store.fail = false
		w.keys("<")
		if w.store.columns != 45 {
			t.Errorf("after a failure %d is kept", w.store.columns)
		}
	})
}

func TestScroll(t *testing.T) {
	for _, width := range []int{170, 50} {
		in(t, width, 20, nil, func(w *world) {
			w.files(changed("a.txt", numbered("old", 100), numbered("new", 100)))
			at := w.m.diffRow()
			w.send(tea.MouseWheelMsg{X: 10, Y: 8, Button: tea.MouseWheelDown})
			if got := w.m.diffRow(); got == at {
				t.Error("the wheel took the cursor along")
			}
			before := w.text()
			w.clickOn("old 9") // what is in sight stays when a line is pressed
			if got := w.cursorLine(); !strings.Contains(got, "old 9") {
				t.Errorf("the cursor is on %q", got)
			}
			// Only what can be done with it comes below it.
			upTo := func(s string) string {
				before, _, _ := strings.Cut(strings.ReplaceAll(s, "▎", " "), "old 9 ")
				return before
			}
			w.want("+ comment")
			if a, b := upTo(w.text()), upTo(before); a != b {
				t.Errorf("a click moved the rows from\n%s to\n%s", b, a)
			}

			x, top := w.at("↑")
			_, bottom := w.at("↓")
			y := (top + bottom) / 2
			w.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
			w.wantNot("old 1 ")
			w.send(tea.MouseMotionMsg{X: x - 9, Y: 0, Button: tea.MouseLeft})
			w.want("old 1")
			w.send(tea.MouseMotionMsg{X: x, Y: 19, Button: tea.MouseLeft})
			w.want("new 100")
			w.send(tea.MouseReleaseMsg{}, tea.MouseMotionMsg{X: x, Y: y})
			w.want("new 100")
			w.click(x, top) // an arrow is one row
			w.want("new 99")
			w.wantNot("new 100")
		})
	}
}

// TestWheelOverList scrolls the list and leaves the focus.
func TestWheelOverList(t *testing.T) {
	in(t, 170, 40, func(o *Options) { o.Settings.FileList.Position = config.PositionBottom }, func(w *world) {
		w.files(shop()...)
		w.wantNot("M README.md")
		at := w.m.layout().list
		w.send(tea.MouseWheelMsg{X: 9, Y: at.y + 2, Button: tea.MouseWheelDown})
		w.want("M README.md", "tab list pane", "cart/cart.go  +")
		// The press is on what was under the mouse.
		w.clickOn("M README.md")
		w.want("README.md  +", "tab diff pane")
	})
}

func TestDiffKeys(t *testing.T) {
	in(t, 170, 30, nil, func(w *world) {
		w.files(shop()...)
		w.keys("ctrl+u", "ctrl+u")
		w.want("enter open")
		w.keys("enter")
		w.want("package cart")
		w.wantNot("enter open", "unmodified")
		w.keys("h")
		w.want("enter open")
		w.keys("right")
		w.want("package cart")
		w.clickOn("line 21")
		w.keys("h")
		w.want("lines wrap: nothing to scroll")
		w.keys("w", "l")
		w.wantNot("nothing to scroll")
		w.keys("h", "]")
		if got := w.cursorLine(); !strings.Contains(got, "Total adds up") {
			t.Errorf("] goes to %q", got)
		}
		w.keys("[")
		w.want("no change above")
		w.keys("]", "]", "]")
		w.want("no change below")
		w.keys("|")
		w.want("split needs 135 columns: showing unified")
		w.keys("|")
		w.wantNot("split needs")
		w.keys("z", "|")
		w.wantNot("split needs")
		if !w.m.diff.Split() {
			t.Error("a pane of 170 columns is not split")
		}
	})
}

// TestPressNothing presses what is there already, and then the hint to quit.
func TestPressNothing(t *testing.T) {
	in(t, 170, 30, nil, func(w *world) {
		w.files(shop()...)
		for _, s := range []string{"1 Changes", " uncommitted", "rexiew"} {
			w.clickOn(s)
			w.want("q quit")
		}
		w.clickOn("q quit")
		if !w.quit {
			t.Error("a press on q quit does not quit")
		}
	})
}

// TestReboundKeys has the hints follow the keys of the config file.
func TestReboundKeys(t *testing.T) {
	in(t, 170, 30, func(o *Options) {
		o.Settings.Keys, _ = keymap.Bind([]keymap.Binding{
			{Table: keymap.Keys, Name: "down", Keys: []string{"n"}},
			{Table: keymap.Keys, Name: "up", Keys: []string{"i"}},
			{Table: keymap.KeysDiff, Name: "next-comment", Keys: []string{"x"}},
		})
	}, func(w *world) {
		w.files(shop()...)
		w.want("n/i move")
		at := w.cursorLine()
		w.keys("j", "down")
		if w.cursorLine() != at {
			t.Error("the default keys still move")
		}
		w.keys("n")
		if w.cursorLine() == at {
			t.Error("n does not move")
		}
	})
}

// TestKeyList has the popup take the keys and the mouse while it is open.
func TestKeyList(t *testing.T) {
	t.Parallel()
	for _, width := range []int{170, 50} {
		in(t, width, 30, nil, func(w *world) {
			w.files(shop()...)
			before := w.text()
			w.keys("?")
			w.want("▾ the diff pane", "rexiew v", "esc close")
			w.wantNot("send the comments", "q quit")
			w.keys("f", "c")
			w.send(tea.MouseWheelMsg{X: 1, Y: 5, Button: tea.MouseWheelDown}, tea.MouseWheelMsg{X: 1, Y: 5, Button: tea.MouseWheelUp})
			w.clickOn("▸ anywhere")
			w.want("▾ anywhere")
			w.keys("pgdown", "down", "up", "ctrl+d", "space", "pgup", "ctrl+u", "z", "enter")
			for _, k := range []string{"esc", "?", "q"} {
				w.keys(k)
				if w.quit || w.m.over != nil {
					t.Fatalf("%s: quit %v, popup %v", k, w.quit, w.m.over)
				}
				if got := w.text(); got != before {
					t.Fatalf("behind it the screen changed to\n%s", got)
				}
				w.keys("?")
			}
			w.clickOn("esc close")
			w.wantNot("▾ the diff pane")
			w.clickOn("? ")
			w.want("▾ the diff pane")
			w.click(w.m.width-1, 0)
			w.wantNot("▾ the diff pane")
			w.keys("?", "ctrl+c")
			if !w.quit {
				t.Error("ctrl+c does not quit from a popup")
			}
		})
	}
	in(t, 170, 30, func(o *Options) { o.Problems = mistakes(1) }, func(w *world) {
		w.files(shop()...)
		w.keys("tab", "?")
		w.want("▾ the file list")
		w.wantNot("● config")
		// It stays open, in the other form, when the screen gets narrow.
		w.send(tea.WindowSizeMsg{Width: 60, Height: 30})
		w.want("not on a narrow screen")
	})
}

// TestTheme draws with what is known of the terminal, and again when it tells
// more.
func TestTheme(t *testing.T) {
	in(t, 100, 20, nil, func(w *world) {
		w.files(shop()...)
		is := func(want string) {
			t.Helper()
			if got := w.m.theme.Name; got != want {
				t.Errorf("the theme is %s, want %s", got, want)
			}
		}
		is("mocha")
		w.send(tea.BackgroundColorMsg{Color: color.White})
		is("latte")
		// What it says goes before what its background looks like.
		w.send(uv.DarkColorSchemeEvent{})
		is("mocha")
		w.send(uv.LightColorSchemeEvent{})
		is("latte")
		w.keys("?")
		w.send(tea.BackgroundColorMsg{}, uv.UnknownOscEvent("\x1b]4;1;rgb:ffff/0000/0000\x07"), uv.UnknownOscEvent("\x1b]4;99;x\x07"), uv.UnknownOscEvent("\x1b]52;c\x07"))
		is("latte")
	})
	in(t, 100, 20, func(o *Options) { o.Settings.Theme.Light, o.Settings.Theme.Dark = "terminal", "terminal" }, func(w *world) {
		w.send(uv.UnknownOscEvent("\x1b]4;1;rgb:ffff/0000/0000\x1b\\"))
		if c := w.m.terminal.ANSI[1]; c == nil {
			t.Error("red is not known")
		} else if r, g, b, _ := c.RGBA(); r != 0xffff || g != 0 || b != 0 {
			t.Errorf("red is %v", c)
		}
	})
	// Against the terminal's own background the whole screen is painted.
	in(t, 100, 20, func(o *Options) { o.Settings.Theme.Mode = config.ModeLight }, func(w *world) {
		w.files(shop()...)
		for _, width := range []int{100, 50} {
			w.send(uv.DarkColorSchemeEvent{}, tea.WindowSizeMsg{Width: width, Height: 20})
			for _, k := range []string{"j", "?", "esc", "z", "z"} {
				w.keys(k)
				for y, l := range w.m.screen().lines {
					for _, r := range l.Runs() {
						if r.Ground == nil {
							t.Fatalf("after %s, %q in row %d has the terminal's background", k, r.Text, y)
						}
					}
				}
			}
		}
	})
}

func TestEmojiWidth(t *testing.T) {
	in(t, 100, 20, nil, func(w *world) {
		w.files(changed("👩‍💻/a.go", "a 👩‍💻 b\n", "a 👩‍💻 c\n"))
		w.keys("?")
		w.send(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset})
		if w.m.pen.Widths != ansi.GraphemeWidth {
			t.Error("the widths are not those the terminal told of")
		}
	})
}

func TestView(t *testing.T) {
	in(t, 100, 20, nil, func(w *world) {
		v := w.m.View()
		if !v.AltScreen || v.MouseMode != tea.MouseModeCellMotion || !v.KeyboardEnhancements.ReportAlternateKeys {
			t.Errorf("the view is %+v", v)
		}
		if n := strings.Count(v.Content, "\n"); n != 19 {
			t.Errorf("the view has %d line breaks", n)
		}
		w.pass(time.Second)
	})
}

// TestWheelInPopups has the wheel do what the arrows do in the lists of the
// popups, also when all of a list is in sight.
func TestWheelInPopups(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ key, row string }{
		"settings": {",", "diff.wrap"},
		"commits":  {"G", "8d0e4b7"},
		"bases":    {"B", "develop"},
		"comments": {"C", "cart.go"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, width := range widths {
				in(t, width, 40, nil, func(w *world) {
					scoped(w)
					w.comments("sum := 0", "SKU ==")
					w.keys(tt.key, "up", "up", "up", "up")
					x, y := w.at(tt.row)
					turn := func(b tea.MouseButton) string {
						w.send(tea.MouseWheelMsg{X: x, Y: y, Button: b})
						return w.text()
					}
					first := w.text()
					if turn(tea.MouseWheelUp) != first {
						t.Errorf("at %d the wheel goes past the first row:\n%s", width, w.text())
					}
					w.keys("down")
					second := w.text()
					w.keys("up")
					if got := turn(tea.MouseWheelDown); got != second || got == first {
						t.Errorf("at %d the wheel does not choose the next row:\n%s", width, got)
					}
					if turn(tea.MouseWheelUp) != first {
						t.Errorf("at %d the wheel does not go back:\n%s", width, w.text())
					}
				})
			}
		})
	}
	// What waits for a second press was asked of the comment from before.
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.comments("sum := 0", "SKU ==")
		w.keys("C", "d")
		w.want("d again to delete")
		x, y := w.at("note 1")
		w.send(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp})
		w.wantNot("again to delete")
		w.keys("d")
		w.want("d again to delete", "Comments (2)")
	})
}
