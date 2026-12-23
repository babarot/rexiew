package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/git"
)

// TestSwitchFiles goes through the files and back, and finds each as it was
// left.
func TestSwitchFiles(t *testing.T) {
	in(t, 170, 20, nil, func(w *world) {
		w.files(shop()...)
		w.keys("j", "j", "j")
		at, text := w.cursorLine(), w.text()
		w.keys("f")
		w.want("cart/cart_test.go  +14 -0")
		w.keys("f")
		w.want("go.mod  +1 -1")
		w.keys("f")
		w.want("README.md  +")
		w.keys("f")
		w.want("cart/cart.go")
		if got := w.cursorLine(); got != at || w.text() != text {
			t.Errorf("the cursor was on %q and is on %q", at, got)
		}
		w.keys("F")
		w.want("README.md  +")
		w.clickOn("cart_test.go")
		w.want("cart/cart_test.go  +14 -0", "tab diff pane")
		w.keys("j")
		w.want("go.mod  +1 -1")
		w.keys("enter")
		w.want("tab list pane")
	})
}

// TestNarrowFiles opens files from the popup, which waits for a second tap.
func TestNarrowFiles(t *testing.T) {
	in(t, 50, 40, nil, func(w *world) {
		w.files(shop()...)
		x, y := w.at("cart/cart.go  ›")
		w.click(x+len("cart/cart.go  "), y)
		w.want("cart/cart_test.go  ›")
		w.click(1, 1)
		w.want("cart/cart.go  ›")

		w.clickOn("cart/cart.go")
		w.want("files (4)", "esc close")
		w.clickOn("go.mod")
		w.want("tap again to open", "cart/cart.go  ›")
		w.pass(tapTime - time.Millisecond)
		w.want("tap again to open")
		w.pass(time.Millisecond)
		w.wantNot("tap again to open")
		// The time of the first tap does not end the wait of a later one.
		w.clickOn("go.mod")
		w.pass(2 * time.Second)
		w.clickOn("cart/cart_test.go")
		w.pass(time.Second)
		w.want("tap again to open")
		w.clickOn("cart/cart_test.go")
		w.wantNot("files (4)")
		w.want("cart/cart_test.go  ›")

		w.keys("z", "j", "enter")
		w.want("go.mod  ›")
		w.wantNot("files (4)")
		w.keys("z")
		w.click(5, 38)
		w.wantNot("files (4)")
		w.keys("z")
		w.clickOn("esc close")
		w.wantNot("files (4)")
		// Without files there is nothing to list.
		w.files()
		w.keys("z")
		w.want("No uncommitted changes")
		w.wantNot("esc close")
	})
}

// TestReload has the cursor stay on its line when the file changes under it,
// and the file stay when others come and go.
func TestReload(t *testing.T) {
	in(t, 170, 20, nil, func(w *world) {
		w.files(shop()...)
		w.keys("j", "j")
		at := w.cursorLine()
		if !strings.Contains(at, "func (c *Cart) Total") {
			t.Fatalf("the cursor is on %q", at)
		}
		row := func() int { return w.m.diffRow() }
		before := row()

		files := shop()
		files[1] = changed("cart/cart.go", oldCart, "// new\n// newer\n"+newCart)
		w.files(append(files, changed("a/first.go", "", "package a\n"))...)
		w.want("+16 -2")
		if got := w.cursorLine(); !strings.Contains(got, "func (c *Cart) Total") || row() != before {
			t.Errorf("the cursor went to %q in row %d, from row %d", got, row(), before)
		}

		// The file has another name: one is still at the same place in it.
		moved := files[1]
		moved.Path, moved.OldPath, moved.Status = "cart/basket.go", "cart/cart.go", git.Renamed
		w.files(files[0], moved, files[2], files[3])
		w.want("cart/cart.go → cart/basket.go")
		if got := w.cursorLine(); !strings.Contains(got, "func (c *Cart) Total") {
			t.Errorf("under its new name the cursor is on %q", got)
		}

		// The file is gone from the changes: the next one in the list comes.
		w.files(files[0], files[2], files[3])
		w.want("cart/cart_test.go  +")
		w.files()
		w.want("No uncommitted changes", "Changes (0)")
		w.keys("j", "f", "]", "enter", "l", "h", "pgdown")
		w.files(files...)
		w.want("cart/cart_test.go  +", "Changes (4)")
	})
}

// diffRow is the row of the screen the cursor of the diff is in.
func (m *model) diffRow() int {
	for y, l := range m.diff.View().Lines {
		if strings.HasPrefix(l.Plain(), "▎") {
			return y
		}
	}
	return -1
}

// TestLateAnswers has files take long. What is shown is always the file asked
// for last.
func TestLateAnswers(t *testing.T) {
	in(t, 170, 20, nil, func(w *world) {
		w.files(shop()...)
		w.wait = 150 * time.Millisecond
		w.keys("f") // it is not shown yet, so the next key waits for it
		w.want("cart/cart.go  +")
		w.keys("f")
		w.want("cart/cart.go  +")
		w.pass(150 * time.Millisecond)
		w.want("cart/cart_test.go  +")
		w.pass(150 * time.Millisecond)
		w.want("go.mod  +")

		w.wait = time.Second
		w.keys("f")
		w.wantNot("Loading")
		w.pass(patience)
		w.want("Loading the file…")
		w.wantNot("go.mod  +1")
		w.keys("F") // back to one that is known, before the answer
		w.want("go.mod  +1 -1")
		w.pass(2 * time.Second)
		w.want("go.mod  +1 -1")
	})
}

// TestHeldKeys has the keys pressed before there is anything on the screen act
// once there is, but for those that lead away.
func TestHeldKeys(t *testing.T) {
	in(t, 170, 20, nil, func(w *world) {
		w.keys("j", "j", "f", "j")
		w.files(shop()...)
		w.want("cart/cart_test.go  +")
		if got := w.cursorLine(); !strings.Contains(got, "test 2") {
			t.Errorf("the cursor is on %q", got)
		}
		w.keys("F")
		if got := w.cursorLine(); !strings.Contains(got, "func (c *Cart) Total") {
			t.Errorf("the cursor of the first file is on %q", got)
		}
	})
	for _, k := range []string{"q", "Q", "ctrl+c"} {
		in(t, 170, 20, nil, func(w *world) {
			w.keys("j", k)
			if !w.quit {
				t.Errorf("%s does not quit while the changes are read", k)
			}
		})
	}
}

func TestRefresh(t *testing.T) {
	in(t, 170, 20, nil, func(w *world) {
		w.files(shop()...)
		w.keys("r")
		if w.read.asked != 1 {
			t.Errorf("r asked %d times", w.read.asked)
		}
		w.read.answers <- changes.Update{State: w.m.state, Asked: true}
		w.settle()
		w.want("read the changes again: nothing new")
	})
	in(t, 170, 20, nil, func(w *world) {
		w.read.answers <- changes.Update{Err: errors.New("git add: \x1b[31mno\nluck")}
		w.settle()
		w.want("Could not read the changes", "luck", "r try again")
		w.keys("j", "r")
		w.files(shop()...)
		w.want("cart/cart.go")
	})
}

// TestNotes has what stands in place of a file without lines, and the word for
// it in the list.
func TestNotes(t *testing.T) {
	t.Parallel()
	file := func(change func(*changes.File)) changes.File {
		f := changed("a/b.dat", "old\n", "new\n")
		change(&f)
		return f
	}
	for _, tt := range []struct {
		f    changes.File
		want []string
	}{
		{file(func(f *changes.File) { f.Skip = git.Binary }), []string{"Binary file", "4 bytes → 4 bytes", " binary "}},
		{file(func(f *changes.File) { f.Skip, f.Old = git.Binary, git.Version{} }), []string{"Binary file", " 4 bytes "}},
		{file(func(f *changes.File) { f.Skip, f.New.Size = git.TooManyBytes, 3_200_000 }), []string{"Too large to show", "3.2 MB", " large "}},
		{file(func(f *changes.File) { f.Skip, f.New.Lines = git.TooManyLines, 60_000 }), []string{"Too large to show", "60,000 lines"}},
		{file(func(f *changes.File) { f.Skip = git.NoRoom }), []string{"Too large to show", "before it", " large "}},
		{file(func(f *changes.File) { f.New, f.New.Mode = f.Old, "100755" }), []string{"Only the file mode changed", "100644 → 100755", " mode "}},
		{file(func(f *changes.File) { f.New, f.OldPath, f.Status = f.Old, "a/a.dat", git.Renamed }), []string{"Moved, with no change inside", "a/a.dat → a/b.dat", " moved "}},
		{changed("a/gone.go", "old\n", ""), []string{"a/gone.go  deleted -1", "D gone.go"}},
		{changes.File{File: git.File{Path: "a/empty", Status: git.Added, New: git.Version{ID: "1", Mode: "100644"}}}, []string{"Empty file", "A empty"}},
	} {
		for _, width := range []int{170, 50} {
			in(t, width, 20, nil, func(w *world) {
				w.files(tt.f)
				if width == 170 {
					w.want(tt.want...)
				}
				w.want(tt.want[0][:9])
				w.keys("j", "]", "[", "l", "h", "enter")
			})
		}
	}
}

// TestPlacesDropped keeps no place of a file that is gone, since each holds on
// to the text of its file.
func TestPlacesDropped(t *testing.T) {
	in(t, 170, 20, nil, func(w *world) {
		files := shop()
		w.files(files...)
		w.keys("f", "f", "f", "f")
		if len(w.m.places) != 4 {
			t.Errorf("%d places are kept of 4 files", len(w.m.places))
		}
		w.files(files[0])
		if len(w.m.places) > 1 {
			t.Errorf("%d places are kept of 1 file", len(w.m.places))
		}
	})
}
