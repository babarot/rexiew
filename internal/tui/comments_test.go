package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/config"
)

// kept are the texts in the file of the comments, sorted.
func (w *world) kept() []string {
	w.t.Helper()
	r, err := w.notes.other.Load(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	s := comment.NewSet(time.Now)
	s.Take(r)
	return texts(s)
}

func texts(s *comment.Set) []string {
	var out []string
	for _, i := range s.List(nil) {
		out = append(out, i.Text)
	}
	slices.Sort(out)
	return out
}

func (w *world) wantKept(want ...string) {
	w.t.Helper()
	if got := w.kept(); !slices.Equal(got, want) {
		w.t.Fatalf("the file has the comments %q, want %q", got, want)
	}
}

func (w *world) wantTexts(want ...string) {
	w.t.Helper()
	if got := texts(w.m.set); !slices.Equal(got, want) {
		w.t.Fatalf("the comments are %q, want %q", got, want)
	}
}

// types sends text as one key press, as an input method does.
func (w *world) types(s string) {
	w.t.Helper()
	w.send(tea.KeyPressMsg{Code: tea.KeyExtended, Text: s})
}

// toLine puts the cursor on the first line of the diff with s.
func (w *world) toLine(s string) {
	w.t.Helper()
	w.m.unask()
	w.m.diff.ClearChoice()
	w.m.diff.Start()
	for range 200 {
		w.m.diff.Down(1)
		c, _ := w.m.diff.Cursor()
		if c.Comment == "" && c.Folded == 0 && strings.Contains(w.m.lines.Rows[c.Row].Text, s) {
			w.send(nil)
			return
		}
	}
	w.t.Fatalf("no line with %q:\n%s", s, w.text())
}

var widths = []int{170, 124, 50}

// TestWrite writes, rewrites and drops a comment by the keys.
func TestWrite(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			w.toLine("Remove(sku string)")
			w.keys("c")
			w.want("cart.go:38", "⇧⏎ newline")
			if width != 50 {
				w.want("enter save", "esc cancel")
				w.wantNot("unsent comments", "q quit")
			}
			w.types("esc") // from an input method: text, and no key
			w.types("q?")
			w.keys("shift+enter")
			w.send(tea.PasteMsg{Content: "over\nlines"})
			w.want("escq?", "over")
			w.keys("enter")
			w.want("comment added")
			w.wantTexts("escq?\nover\nlines")
			w.wantKept("escq?\nover\nlines")
			w.keys("esc")
			if width == 50 {
				w.want("●1")
			} else {
				w.want("● 1 unsent comment ", "●1", "c edit comment")
			}

			// The same line opens the same comment.
			w.keys("c")
			w.types("!")
			w.keys("enter")
			w.want("comment updated")
			w.wantKept("escq?\nover\nlines!")
			w.keys("e")
			w.types("dropped")
			w.keys("esc")
			w.wantNot("dropped", "comment updated")
			w.wantKept("escq?\nover\nlines!")

			// On the box itself enter does it too.
			w.keys("n")
			w.want("↑↓ move")
			w.keys("enter", "ctrl+u", "backspace", "ctrl+u", "backspace", "ctrl+u")
			w.keys("enter")
			w.want("empty: the comment is kept")
			w.wantTexts("escq?\nover\nlines!")

			// Nothing written is nothing to keep.
			w.toLine("SKU ==")
			w.keys("c", "space", "enter")
			w.wantTexts("escq?\nover\nlines!")
			w.keys("e")
			w.want("opened cart/cart.go:40")
		})
	}
}

// TestCursor has the cursor of the terminal where the next character goes, for
// an input method to open there, and only while one can write.
func TestCursor(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, func(o *Options) { o.Settings.FileList.Position = config.PositionLeft }, func(w *world) {
			w.files(shop()...)
			if c := w.m.View().Cursor; c != nil {
				t.Errorf("before anything is written the cursor is at %v", c)
			}
			w.toLine("Remove(sku string)")
			w.keys("c")
			w.types("ab日本")
			c := w.m.View().Cursor
			x, y := w.at("ab日本")
			if c == nil || c.X != x+6 || c.Y != y {
				t.Fatalf("the cursor is at %+v, and the text at %d,%d", c, x, y)
			}
			w.keys("left")
			if c := w.m.View().Cursor; c.X != x+4 {
				t.Errorf("a character to the left it is at %+v", c)
			}
			w.keys("esc")
			if c := w.m.View().Cursor; c != nil {
				t.Errorf("after it the cursor is at %v", c)
			}
		})
	}
}

// TestPressElsewhere saves what is written by whatever is pressed, but for what
// is a part of writing.
func TestPressElsewhere(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		press func(w *world)
		saves bool
		want  string
	}{
		"a line":            {func(w *world) { w.clickOn("sum := 0") }, true, "comment saved"},
		"a file":            {func(w *world) { w.clickOn("go.mod") }, true, "go.mod  +1 -1"},
		"the list's title":  {func(w *world) { w.clickOn("Changes (") }, true, "comment saved"},
		"the pane's title":  {func(w *world) { w.clickOn("cart/cart.go  +") }, true, "comment saved"},
		"the empty header":  {func(w *world) { w.click(120, 0) }, true, "comment saved"},
		"a tab":             {func(w *world) { w.clickOn("Files") }, true, "Files (4)"},
		"the tab of the PR": {func(w *world) { w.clickOn("PR") }, true, "The PR tab needs"},
		"the text":          {func(w *world) { w.clickOn("written") }, false, "written"},
		"the bottom row":    {func(w *world) { w.click(150, 39) }, false, "enter save"},
		"the border":        {func(w *world) { w.clickOn("⋮") }, false, "enter save"},
		"the wheel":         {func(w *world) { w.send(tea.MouseWheelMsg{X: 20, Y: 20, Button: tea.MouseWheelUp}) }, false, "enter save"},
		"the hint to save":  {func(w *world) { w.clickOn("enter save") }, true, "comment added"},
		"the save button":   {func(w *world) { w.clickOn("save · cancel") }, true, "comment added"},
		"a new size":        {func(w *world) { w.send(tea.WindowSizeMsg{Width: 100, Height: 30}) }, false, "written"},
		"ctrl+c":            {func(w *world) { w.keys("ctrl+c") }, false, "written"},
		"the right button":  {func(w *world) { w.send(tea.MouseClickMsg{X: 5, Y: 5, Button: tea.MouseRight}) }, false, "written"},
		"tab":               {func(w *world) { w.keys("tab") }, false, "enter save"},
		"a key of the diff": {func(w *world) { w.keys("pgdown", "ctrl+d") }, false, "enter save"},
	} {
		in(t, 170, 40, nil, func(w *world) {
			w.files(shop()...)
			w.toLine("Remove(sku string)")
			w.keys("c")
			w.types("written")
			tt.press(w)
			w.want(tt.want)
			if got := !w.m.writing(); got != tt.saves {
				t.Errorf("%s: saved %v", name, got)
			}
			if tt.saves {
				w.wantKept("written")
			}
			// It is kept at the end in any case.
			if err := w.m.keepAll(t.Context()); err != nil {
				t.Error(err)
			}
			w.wantKept("written")
		})
	}
}

// TestCancelButton asks once more when there is something to lose, and an old
// timer does not end a new wait.
func TestCancelButton(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.toLine("Remove(sku string)")
		w.keys("c")
		x, y := w.at("save · cancel")
		w.click(x+len("save . "), y)
		if w.m.writing() {
			t.Fatal("nothing was written, and it still asks")
		}
		w.keys("c")
		w.types("x")
		cancel := func() {
			t.Helper()
			l := w.text()
			if strings.Contains(l, "click again") {
				w.clickOn("click again")
				return
			}
			x, y := w.at("save · cancel")
			w.click(x+len("save . "), y)
		}
		cancel()
		w.want("click again")
		w.pass(askTime - time.Millisecond)
		w.want("click again")
		w.pass(time.Millisecond)
		w.wantNot("click again")
		cancel()
		w.pass(2 * time.Second)
		w.types("y") // it ends the wait
		w.wantNot("click again")
		cancel()
		w.pass(time.Second)
		w.want("click again")
		cancel()
		if w.m.writing() {
			t.Fatal("it is not dropped")
		}
		w.wantTexts()
	})
}

func TestDelete(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			w.toLine("Remove(sku string)")
			w.keys("d")
			w.want("no comment here")
			w.keys("c", "x", "enter", "d")
			w.want("d delete", "esc keep")
			w.keys("esc")
			w.wantNot("esc keep")
			w.keys("d", "j", "d")
			if w.m.set.Len() != 1 {
				t.Fatal("another key did not end the wait")
			}
			w.toLine("Remove(sku string)")
			w.keys("d")
			w.pass(askTime)
			w.wantNot("esc keep")
			w.keys("d")
			w.pass(2 * time.Second)
			w.want("esc keep")
			w.keys("d")
			w.want("comment deleted")
			w.wantKept()
			if got := w.cursorLine(); !strings.Contains(got, "Remove(sku string)") {
				t.Errorf("the cursor went to %q", got)
			}

			// By the mouse.
			w.keys("c", "y", "enter", "esc")
			x, y := w.at("cart.go:38")
			for i, l := range strings.Split(w.text(), "\n") {
				if before, _, ok := strings.Cut(l, "delete"); ok && i < 38 && !strings.Contains(l, "cancel") {
					x, y = len([]rune(before)), i
				}
			}
			w.click(x, y)
			if w.m.set.Len() != 1 {
				t.Fatal("one press deleted it")
			}
			w.clickOn("again")
			w.wantTexts()
		})
	}
}

// TestChoose comments on several lines, chosen in each way.
func TestChoose(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.toLine("Remove(sku string)")
		w.keys("v", "j", "j", "j")
		w.want("j/k stretch", "c comment on 4 lines", "v clear", "esc clear")
		w.keys("esc")
		w.wantNot("stretch")
		w.keys("v", "k", "enter")
		w.want("cart.go:40-41")
		w.keys("esc", "space", "space")
		w.want("space add line", "c comment on 2 lines")
		w.keys("c")
		w.types("two")
		w.keys("enter", "space", "f")
		w.wantNot("add line")
	})
	// The numbers are dragged, past the edge too.
	in(t, 170, 20, nil, func(w *world) {
		w.files(changed("a.txt", "", numbered("new", 100)))
		_, y := w.at("new 5")
		w.send(tea.MouseClickMsg{X: 8, Y: y, Button: tea.MouseLeft}, tea.MouseMotionMsg{X: 8, Y: y + 2, Button: tea.MouseLeft})
		w.want("comment on 3 lines")
		w.send(tea.MouseMotionMsg{X: 8, Y: 19, Button: tea.MouseLeft})
		w.pass(10 * dragGap)
		top, _, _ := strings.Cut(strings.Split(w.text(), "\n")[2], "+")
		if strings.Contains(top, " 1 ") {
			t.Fatalf("the lines do not go on:\n%s", w.text())
		}
		before := w.text()
		w.send(timeUpMsg{&w.m.dragOn, w.m.dragOn.n - 1, func() tea.Cmd { t.Error("an old timer runs"); return nil }}) // of a drag that is over
		if w.text() != before {
			t.Error("an old timer moves the lines")
		}
		w.send(tea.MouseReleaseMsg{X: 8, Y: 19, Button: tea.MouseLeft})
		before = w.text()
		w.pass(time.Second)
		if w.text() != before {
			t.Error("the lines go on after the release")
		}
		w.clickOn("+ comment")
		w.want("a.txt:5-")
		w.keys("esc")
	})
	in(t, 50, 40, nil, func(w *world) {
		w.files(changed("a.txt", "", numbered("new", 30)))
		w.clickOn("new 5")
		w.clickOn("+ select")
		w.clickOn("new 8")
		w.clickOn("+ comment")
		w.want("a.txt:5-8")
	})
}

func TestDoubleClick(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.clickOn("sum := 0")
		w.pass(time.Second)
		w.clickOn("sum := 0")
		if w.m.writing() {
			t.Fatal("two slow clicks open a comment")
		}
		w.pass(time.Second)
		w.clickOn("sum := 0")
		w.clickOn("sum := 0")
		w.want("cart.go:29")
		w.types("why")
		w.keys("enter")
		w.pass(time.Second)
		w.clickOn("why")
		if w.m.writing() {
			t.Fatal("one click on a comment opens it")
		}
		w.clickOn("why")
		if !w.m.writing() {
			t.Fatal("the second click on a comment does not open it")
		}
	})
}

// comments puts a comment on each of the lines.
func (w *world) comments(lines ...string) {
	w.t.Helper()
	for i, l := range lines {
		w.toLine(l)
		w.keys("c")
		w.types(fmt.Sprintf("note %d", i+1))
		w.keys("enter", "esc")
	}
}

func TestNextComment(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("n")
		w.want("no comment below")
		w.comments("sum := 0", "SKU ==")
		w.keys("N")
		w.want("enter edit", "d delete")
		w.keys("N")
		w.want("no comment above")
		w.keys("n")
		w.wantNot("no comment")
		w.keys("n")
		w.want("no comment below")
	})
}

// TestHeldFold has the lines of a fold stay open for a comment in them.
func TestHeldFold(t *testing.T) {
	t.Parallel()
	in(t, 170, 60, nil, func(w *world) {
		w.files(shop()...)
		w.keys("k", "k", "k", "k", "k")
		w.want("enter open")
		w.keys("enter", "c")
		w.types("up here")
		w.keys("enter", "j", "h")
		w.want("a comment is in these lines: they stay open")
	})
}

// TestCommentList goes through the comments of several files.
func TestCommentList(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			w.keys("C")
			w.want("no comments yet")
			w.comments("sum := 0", "SKU ==")
			w.keys("f")
			w.toLine("test 3")
			w.keys("c")
			w.types("note 3")
			w.keys("enter", "esc")
			w.keys("C")
			w.want("Comments (3)", "cart/cart.go  2", "cart/cart_test.go  1", "note 1", "note 3", "enter jump", "e edit", "d delete", "esc close")
			w.want("▎ 3 ")
			golden(t, fmt.Sprintf("comments-%d", width), w.text())
			w.keys("k", "k", "k")
			w.keys("enter")
			w.wantNot("Comments (")
			w.want("cart/cart.go ")
			if c, _ := w.m.diff.Cursor(); c.New != 29 || c.Comment == "" {
				t.Errorf("the cursor went to %+v", c)
			}
			w.keys("C", "j", "j", "e")
			w.want("cart_test.go:3")
			w.types("?")
			w.keys("enter", "C", "d")
			w.want("d again to delete", "esc keep")
			w.keys("esc")
			w.want("kept the comment", "Comments (3)")
			w.keys("d")
			w.pass(askTime)
			w.wantNot("again to delete")
			w.keys("d", "d")
			w.want("Comments (2)", "comment deleted")
			w.wantKept("note 1", "note 2")

			// The mouse: a click chooses, the second goes there.
			w.clickOn("note 1")
			w.want("Comments (2)")
			w.pass(askTime)
			w.clickOn("note 1")
			w.want("Comments (2)")
			w.clickOn("note 1")
			w.wantNot("Comments (2)")
			w.keys("C")
			w.click(1, 1)
			w.wantNot("Comments (2)")
			w.keys("C", "d", "d", "d", "d")
			w.wantNot("Comments (")
			w.wantKept()
		})
	}
}

// TestAnotherKeyKeeps has another key end the wait for the second one that deletes,
// in the list of comments as in the diff, though it does nothing else.
func TestAnotherKeyKeeps(t *testing.T) {
	t.Parallel()
	for _, open := range [][]string{nil, {"C"}} {
		in(t, 170, 40, nil, func(w *world) {
			w.files(shop()...)
			w.comments("sum := 0")
			w.keys(open...)
			for name, other := range map[string]func(){
				"a key of nothing": func() { w.keys("x") },
				"a paste":          func() { w.send(tea.PasteMsg{Content: "x"}) },
			} {
				w.keys("d")
				w.want("again to delete", "esc keep")
				other()
				w.wantNot("again to delete", "esc keep")
				w.keys("d")
				w.want("again to delete")
				if w.m.set.Len() != 1 {
					t.Fatalf("%v, %s: the comment is deleted", open, name)
				}
				w.pass(askTime)
			}
			w.keys("d", "d")
			w.wantKept()
		})
	}
}

// TestCommentNotShown tells of a comment whose file did not stay among the
// changes: it is in the Files tab, and can still be deleted.
func TestCommentNotShown(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		files := shop()
		w.files(files...)
		w.comments("sum := 0")
		w.tree.files["cart/cart.go"] = oldCart
		w.files(files[0])
		w.keys("C")
		w.want("in Files", "29")
		w.keys("enter")
		w.want("Files (", "went to Files", "note 1")
		w.keys("1", "C", "d", "d")
		w.wantKept()
	})
}

// TestFollow has comments go with their lines, in the same frame as those.
func TestFollow(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			files := shop()
			w.files(files...)
			w.comments("sum := 0", "SKU ==")
			w.wait = 300 * time.Millisecond
			above := "// new\n// newer\n" + newCart
			files[1] = changed("cart/cart.go", oldCart, above)
			w.files(files...)
			w.wantNot("// newer", "followed")
			w.want("cart.go:29")
			w.pass(300 * time.Millisecond)
			w.want("cart.go:31", "cart/cart.go changed · 2 comments followed")
			w.pass(messageTime)
			golden(t, fmt.Sprintf("followed-%d", width), w.text())

			// The line is rewritten: the comment stays there, and says so.
			files[1] = changed("cart/cart.go", oldCart, strings.Replace(above, "sum := 0", "total := 1.5", 1))
			w.files(files...)
			w.pass(300 * time.Millisecond)
			w.want("1 comment is stale", "stale")
			// Rewritten, it is about the code as it is now.
			w.keys("N", "N", "enter")
			w.types("!")
			w.keys("enter", "esc")
			if w.m.set.Stale() != 0 {
				t.Errorf("it is still stale:\n%s", w.text())
			}
			w.wantKept("note 1!", "note 2")

			// One that is known comes back at once, with the comments.
			files[1] = changed("cart/cart.go", oldCart, above)
			w.files(files...)
			w.want("cart/cart.go changed")
		})
	}
}

// TestRereadWaits keeps the lines under a comment that is being written as they
// are, and brings the changes in afterwards.
func TestRereadWaits(t *testing.T) {
	t.Parallel()
	for _, end := range []string{"enter", "esc"} {
		in(t, 170, 40, nil, func(w *world) {
			files := shop()
			w.files(files...)
			w.toLine("SKU ==")
			w.keys("c")
			w.types("why")
			files[1] = changed("cart/cart.go", oldCart, "// new\n"+newCart)
			w.files(files...)
			w.pass(time.Second)
			w.want("cart.go:40", "+14 -2")
			w.keys(end)
			w.want("+15 -2")
			if end == "enter" {
				w.want("cart.go:41")
			}
		})
	}
	// A comment that is begun and saved while the changes are being prepared is
	// followed as well.
	in(t, 170, 40, nil, func(w *world) {
		files := shop()
		w.files(files...)
		w.wait = 300 * time.Millisecond
		files[1] = changed("cart/cart.go", oldCart, "// new\n"+newCart)
		w.files(files...)
		w.toLine("SKU ==")
		w.keys("c")
		w.types("why")
		w.keys("enter")
		w.pass(300 * time.Millisecond)
		w.pass(300 * time.Millisecond)
		w.want("cart.go:41", "+15 -2")
		for _, b := range w.m.page.Boxes {
			if got := w.m.lines.Rows[b.From].Text; !strings.Contains(got, "SKU ==") {
				t.Errorf("the comment is on %q", got)
			}
		}
	})
}

// TestSaveSlow never has two saves at a time, and one more after a slow one for
// what was written meanwhile.
func TestSaveSlow(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.notes.wait = time.Second
		w.comments("sum := 0", "SKU ==", "return false")
		w.wantTexts("note 1", "note 2", "note 3")
		w.wantKept()
		w.pass(time.Second)
		w.wantKept("note 1")
		w.pass(time.Second)
		w.wantKept("note 1", "note 2", "note 3")
		if w.notes.most != 1 || w.notes.saves != 2 {
			t.Errorf("%d saves, %d at a time", w.notes.saves, w.notes.most)
		}
	})
}

func TestSaveFailsAndWorksAgain(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.notes.err = errors.New("no room\x1b[31m")
		w.comments("sum := 0")
		w.keys("c", "!", "enter")
		w.wantTexts("note 1!")
		w.wantKept()
		// The failure is told once.
		w.want("comment updated")
		w.notes.err = nil
		w.pass(saveRetry)
		w.wantKept("note 1!")
		w.notes.err = errors.New("no room")
		w.keys("c", "?")
		w.keys("enter")
		w.want("could not save the comments: no room")
		if err := w.m.keepAll(t.Context()); err == nil {
			t.Error("the last save failed, and nobody was told")
		}
	})
}

// other has another rexiew write a comment on a line of a file.
func (w *world) other(f changes.File, row int, s string) {
	w.t.Helper()
	set, rows := comment.NewSet(time.Now), textOf(f).Rows
	set.Save(set.Page(uncommitted, commented(f), rows).Start(row, row, nil), s)
	c, _ := set.Unsaved()
	if _, err := w.notes.other.Save(context.Background(), c); err != nil {
		w.t.Fatal(err)
	}
}

// before is the world before it starts, for what is to be there by then.
func before(t *testing.T, o *Options) *world {
	t.Helper()
	n, ok := o.Comments.(*notes)
	if !ok {
		t.Fatalf("the comments are %T", o.Comments)
	}
	return &world{t: t, notes: n}
}

// TestComeBack has the comments of the last time there, on the lines as they
// are now, and those of another rexiew once it writes them.
func TestComeBack(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 44, func(o *Options) {
			w := before(t, o)
			f := shop()[1]
			w.other(f, len(textOf(f).Rows)-3, "from last time")
		}, func(w *world) {
			files := shop()
			files[1] = changed("cart/cart.go", oldCart, "// new\n"+newCart)
			w.files(files...)
			w.want("1 unsent comment is back", "from last time")
			b := w.m.page.Boxes[0]
			if got, want := w.m.lines.Rows[b.From].Text, b.Code.Rows[0].Text; got != want {
				t.Errorf("it is on %q and was on %q", got, want)
			}
			w.other(shop()[1], len(textOf(shop()[1]).Rows)-5, "from the other") // on the lines of before
			w.pass(2 * time.Second)
			w.wantTexts("from last time", "from the other")
			w.keys("esc")
			if width != 50 {
				w.want("● 2 unsent comments")
			}
		})
	}
}

// TestBrokenFile sets it aside and says so, and TestNewerFile leaves it alone.
func TestBrokenFile(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, func(o *Options) { spoil(t, o, "{ not JSON") }, func(w *world) {
		w.files(shop()...)
		w.want("the comments could not be read: kept as ")
		if found, _ := filepath.Glob(filepath.Join(filepath.Dir(w.notes.LogValue().String()), "*.bad*")); len(found) != 1 {
			t.Errorf("set aside are %q", found)
		}
		w.comments("sum := 0")
		w.wantKept("note 1")
	})
}

func TestNewerFile(t *testing.T) {
	t.Parallel()
	const newer = `{"format": 99}`
	in(t, 170, 40, func(o *Options) { spoil(t, o, newer) }, func(w *world) {
		w.files(shop()...)
		w.want("a newer rexiew keeps the comments here")
		w.comments("sum := 0")
		w.wantTexts("note 1")
		w.pass(time.Minute)
		if err := w.m.keepAll(t.Context()); !errors.Is(err, comment.ErrNewer) {
			t.Errorf("at the end: %v", err)
		}
		if b, err := os.ReadFile(w.notes.LogValue().String()); err != nil || string(b) != newer {
			t.Errorf("the file is %q, %v", b, err)
		}
	})
}

// spoil puts s in place of the comments.
func spoil(t *testing.T, o *Options, s string) {
	t.Helper()
	w := before(t, o)
	w.other(shop()[1], 3, "x") // for the folder to be there
	if err := os.WriteFile(w.notes.LogValue().String(), []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestQuitDropping asks once more, and any other key or press keeps them.
func TestQuitDropping(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 44, nil, func(w *world) {
			w.files(shop()...)
			w.comments("sum := 0", "SKU ==")
			for _, no := range []func(){func() { w.keys("esc") }, func() { w.keys("j") }, func() { w.clickOn("return false") }} {
				w.keys("Q")
				w.want("Q drop 2 comments and quit", "esc keep")
				w.pass(time.Minute)
				w.want("Q drop 2")
				no()
				w.wantNot("Q drop 2")
			}
			w.keys("Q")
			if w.quit {
				t.Fatal("it quit without asking")
			}
			w.clickOn("Q drop 2")
			if !w.quit {
				t.Fatal("it does not quit")
			}
			if err := w.m.keepAll(t.Context()); err != nil {
				t.Error(err)
			}
			w.wantKept()
		})
	}
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("Q")
		if !w.quit {
			t.Error("without comments there is nothing to ask")
		}
	})
}

// TestQuitDroppingWithShift has the terminal tell of shift on its way to the
// second Q, which is no other key.
func TestQuitDroppingWithShift(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.comments("sum := 0")
		shift := tea.KeyPressMsg{Code: tea.KeyLeftShift, Mod: tea.ModShift}
		w.send(shift)
		w.keys("Q")
		w.want("Q drop 1 comment and quit")
		w.send(shift)
		w.want("Q drop 1 comment and quit")
		w.keys("Q")
		if !w.quit {
			t.Error("it does not quit")
		}
	})
}

// TestEndInTheMiddle keeps what is written when the program ends, also while a
// save goes on.
func TestEndInTheMiddle(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.notes.wait = 2 * time.Second
		w.comments("sum := 0")
		w.toLine("SKU ==")
		w.keys("c")
		w.types("not saved")
		ctx, end := context.WithCancel(context.Background())
		end()
		w.m.jobs.stop()
		if err := w.m.keepAll(ctx); err != nil {
			t.Error(err)
		}
		w.wantKept("not saved", "note 1")

	})
	// A save that hangs does not keep the program, and the next one has all.
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("c")
		w.types("not saved")
		w.notes.wait = time.Hour
		begun := time.Now()
		if err := w.m.keepAll(context.Background()); err == nil || time.Since(begun) > lastSave {
			t.Errorf("after %v: %v", time.Since(begun), err)
		}
		w.notes.wait = 0
		if err := w.m.keepAll(context.Background()); err != nil {
			t.Error(err)
		}
		w.wantKept("not saved")
	})
}

// TestHeldText has keys that were held back go into the comment that one of
// them opens.
func TestHeldText(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.keys("c", "a", "space", "?", "enter")
		w.files(shop()...)
		w.wantTexts("a ?")
	})
}

func TestTooLong(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("c")
		w.send(tea.PasteMsg{Content: strings.Repeat("x", 70<<10)})
		w.want("a comment holds 64 KB")
		w.keys("esc")
	})
}

// TestEndFromOutside saves what is written as soon as the context ends, with
// no help of the event loop, and only once when both ways to save run.
func TestEndFromOutside(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("c")
		w.types("not saved")
		w.notes.wait = time.Second
		ctx, end := context.WithCancel(context.Background())
		wait := w.m.keepWhenDone(ctx)
		end()
		synctest.Wait()
		wait() // as Run does, whenever the event loop gives up
		w.wantKept("not saved")
		if err, _ := w.m.finish(ctx, io.Discard); err != nil {
			t.Error(err)
		}
		w.wantKept("not saved")
		if w.notes.saves != 1 {
			t.Errorf("%d saves", w.notes.saves)
		}
		// Nothing changes the comments any more.
		w.types("late")
		w.keys("enter")
		w.wantTexts("not saved")
	})
	in(t, 170, 40, nil, func(w *world) { // the end comes from within
		ctx, end := context.WithCancel(context.Background())
		w.m.keepWhenDone(ctx)()
		end()
		synctest.Wait()
		if w.m.ended {
			t.Error("it saves although it was told not to")
		}
	})
}

// TestEndWithSlowJob does not have the last save wait for what still runs.
func TestEndWithSlowJob(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("c")
		w.types("not saved")
		release, over := make(chan struct{}), make(chan struct{})
		w.run(w.m.jobs.run(func() tea.Msg { <-release; return nil }))
		synctest.Wait()
		go func() {
			defer close(over)
			_, _ = w.m.finish(context.Background(), io.Discard)
		}()
		time.Sleep(time.Second)
		w.wantKept("not saved")
		select {
		case <-over:
			t.Error("it did not wait for the job at all")
		default:
		}
		close(release)
		<-over
	})
}

// TestOnePress does not take a press with two characters for two presses.
func TestOnePress(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.comments("sum := 0")
		w.types("QQ")
		w.want("Q drop 1 comment")
		w.keys("esc")
		w.types("dd")
		w.want("esc keep")
		w.keys("esc")
		w.keys("C")
		w.types("dd")
		w.want("again to delete")
		w.keys("esc", "esc")
		w.wantTexts("note 1")
		w.types("QQ")
		w.keys("Q")
		if !w.quit {
			t.Error("the next press does not quit")
		}
	})
	// Also when the press was held back.
	in(t, 170, 40, nil, func(w *world) {
		files := shop()
		w.files(files...)
		w.keys("f")
		w.comments("test 3")
		w.keys("F")
		w.wait = patience / 2
		files[2] = changed("cart/cart_test.go", "", numbered("test", 15))
		w.files(files...)
		w.keys("f")
		w.types("nddd")
		w.wantNot("esc keep")
		w.pass(patience / 2)
		w.want("esc keep")
		w.wantTexts("note 1")
	})
}

// TestQuestionEnds has the wheel and a paste end the question of Q.
func TestQuestionEnds(t *testing.T) {
	t.Parallel()
	for _, msg := range []tea.Msg{
		tea.MouseWheelMsg{X: 5, Y: 5, Button: tea.MouseWheelDown}, tea.PasteMsg{Content: "Q"},
	} {
		in(t, 170, 40, nil, func(w *world) {
			w.files(shop()...)
			w.comments("sum := 0")
			w.keys("Q")
			w.send(msg)
			w.wantNot("Q drop")
			w.keys("Q")
			if w.quit {
				t.Errorf("after %T one Q quits", msg)
			}
		})
	}
}

// TestNotPlacedYet neither opens a comment that is not on the screen yet, nor
// has another be written in its place.
func TestNotPlacedYet(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.toLine("sum := 0")
		c, _ := w.m.diff.Cursor()
		w.other(shop()[1], c.Row, "hidden")
		r, err := w.notes.Load(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		w.m.takeComments(r) // and nothing after it yet
		for name, open := range map[string]func(){
			"c":       func() { w.m.comment() },
			"rewrite": func() { w.m.rewrite(w.m.set.List(nil)[0].ID) },
			"list":    func() { w.m.goTo(w.m.set.List(nil)[0].ID, true) },
		} {
			open()
			if w.m.writing() {
				t.Fatalf("%s opens a comment that cannot be seen", name)
			}
			w.want("just being placed")
			w.wantNot("edit comment")
		}
		w.send(nil) // now it is placed
		w.want("hidden")
		w.keys("c")
		if d, _ := w.m.diff.Writing(); d.Text != "hidden" {
			t.Errorf("c opens %q", d.Text)
		}
	})
}

// TestNoChangesRead goes to a comment when the changes cannot be read: it is
// not to be told to wait for what does not come, and is shown in the file.
func TestNoChangesRead(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.whole(shop()...)
		w.read.answers <- changes.Update{Err: errors.New("git: no luck")}
		w.settle()
		w.other(shop()[1], 0, "hidden")
		r, err := w.notes.Load(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		w.m.takeComments(r)
		w.run(w.m.goTo(w.m.set.List(nil)[0].ID, false))
		w.settle()
		w.want("went to Files", "hidden")
	})
}

func TestClean(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		begun := time.Now()
		w.pass(time.Minute - time.Millisecond)
		if len(w.notes.clean) != 0 {
			t.Error("it cleans too early")
		}
		w.pass(time.Millisecond)
		w.pass(time.Hour)
		if len(w.notes.clean) != 1 || w.notes.clean[0].Sub(begun) != time.Minute {
			t.Errorf("it cleaned at %v, after %v", w.notes.clean, begun)
		}
	})
}

// TestOtherChanges has another rexiew rewrite and delete a comment.
func TestOtherChanges(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.comments("sum := 0", "SKU ==")
		ctx, other := context.Background(), comment.NewSet(time.Now)
		save := func(change func(items []comment.Item)) {
			t.Helper()
			r, err := w.notes.other.Load(ctx)
			if err != nil {
				t.Fatal(err)
			}
			other.Take(r)
			change(other.List(nil))
			c, _ := other.Unsaved()
			if r, err = w.notes.other.Save(ctx, c); err != nil {
				t.Fatal(err)
			}
			other.Take(r)
			w.pass(2 * time.Second)
		}
		save(func(items []comment.Item) {
			d, _ := other.Edit(items[0].ID)
			other.Save(d, "rewritten")
		})
		w.want("rewritten")
		w.wantNot("note 1")
		// The one that is being rewritten here is deleted there: what is
		// written here stays.
		w.keys("c", "!")
		save(func(items []comment.Item) {
			for _, i := range items {
				other.Delete(i.ID)
			}
		})
		w.want("note 2!")
		w.wantNot("rewritten")
		w.keys("enter")
		w.wantTexts("note 2!")
		w.wantKept("note 2!")
	})
}

// TestBreaksMeanwhile has the file break, or a newer rexiew write it, while the
// program runs.
func TestBreaksMeanwhile(t *testing.T) {
	t.Parallel()
	put := func(w *world, s string) {
		w.t.Helper()
		if err := os.WriteFile(w.notes.LogValue().String(), []byte(s), 0o600); err != nil {
			w.t.Fatal(err)
		}
	}
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.comments("sum := 0")
		put(w, "{ broken")
		w.pass(2 * time.Second)
		w.want("could not be read: kept as")
		w.wantTexts("note 1")
		w.wantKept("note 1")
	})
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.comments("sum := 0")
		const newer = `{"format": 99}`
		put(w, newer)
		w.pass(2 * time.Second)
		w.want("a newer rexiew keeps the comments here")
		w.comments("SKU ==")
		w.wantTexts("note 1", "note 1")
		w.pass(time.Minute)
		b, err := os.ReadFile(w.notes.LogValue().String())
		if err != nil || string(b) != newer {
			t.Errorf("the file is %q, %v", b, err)
		}
	})
}

// TestWritingOnATinyScreen goes to another scope where the header has the row of
// the keys: the comment is saved there too.
func TestWritingOnATinyScreen(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.toLine("Remove(sku string)")
		w.keys("c")
		w.types("written")
		w.send(tea.WindowSizeMsg{Width: 170, Height: 1})
		w.clickOn(" branch")
		if w.m.writing() {
			t.Fatal("it is still written")
		}
		w.wantKept("written")
	})
}
