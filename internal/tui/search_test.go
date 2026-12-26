package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
)

// library puts the files of a repository into the tree, those of shop as they
// are now and some that did not change.
func (w *world) library() {
	files := map[string]string{
		"LICENSE":                "Free for all.\n",
		"cart/price.go":          "package cart\n\n// Price is what an item costs.\ntype Price int\n",
		"docs/日本語.md":            "# 使い方\n\ncart を使う。\n",
		"internal/tax/rate.go":   "package tax\n\n// Rate is for a cart of any country.\nfunc Rate(country string) int { return 10 }\n",
		"internal/tax/tables.go": "package tax\n" + strings.Repeat("// one more country\n", 30),
	}
	for _, f := range shop() {
		files[f.Path] = f.New.Text
	}
	w.tree.mu.Lock()
	w.tree.files = files
	w.tree.mu.Unlock()
}

// found lets a search end.
func (w *world) found() {
	w.t.Helper()
	w.pass(searchPause)
}

func (w *world) finder() *finder {
	f, ok := w.m.searcher.(*finder)
	if !ok {
		w.t.Fatalf("the files are searched by a %T", w.m.searcher)
	}
	return f
}

func TestSearchScreens(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		do   func(w *world)
	}{
		{"find", func(w *world) { w.keys("ctrl+f"); w.types("item") }},
		{"find-none", func(w *world) { w.keys("ctrl+f"); w.types("nowhere") }},
		{"line", func(w *world) { w.keys(":"); w.types("99") }},
		{"search-files", func(w *world) { w.keys("/"); w.types("ca"); w.found() }},
		{"search-code", func(w *world) { w.keys("/", "tab"); w.types("cart"); w.found(); w.keys("down") }},
		{"search-nothing", func(w *world) { w.keys("/", "tab"); w.types("nowhere"); w.found() }},
	} {
		for _, width := range []int{170, 124, 50} {
			height := 40
			if width == 50 {
				height = 50
			}
			in(t, width, height, nil, func(w *world) {
				w.library()
				w.files(shop()...)
				w.showCart()
				tt.do(w)
				golden(t, fmt.Sprintf("%s-%d", tt.name, width), w.text())
			})
		}
	}
}

// showCart shows cart.go also on a narrow screen, whose list begins elsewhere.
func (w *world) showCart() {
	w.m.list.ShowFile("cart/cart.go")
	w.run(w.m.follow())
	w.settle()
	w.send(tea.WindowSizeMsg{Width: w.m.width, Height: w.m.height})
}

func TestFindInFile(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("ctrl+f")
		w.want("find  in cart.go", "esc close")
		w.wantNot("enter next")
		w.types("item")
		w.want("find  item", "1/", "enter next", "↑ previous")
		first := w.cursorLine()
		w.keys("enter")
		w.want("2/")
		w.keys("up")
		w.want("1/")
		if w.cursorLine() != first {
			t.Errorf("the cursor is on %q, want %q", w.cursorLine(), first)
		}
		// Letters that are keys elsewhere are text, and so is all of a paste.
		w.keys("backspace", "backspace", "backspace", "backspace")
		w.types("sq?/")
		w.want("find  sq?/", "no matches")
		w.keys("ctrl+u")
		w.send(tea.PasteMsg{Content: "it.\nSKU"})
		w.want("find  it. SKU")
		w.keys("ctrl+u")
		w.send(tea.KeyPressMsg{Code: tea.KeyExtended, Text: "quantity"})
		w.want("find  quantity", "1/1")
		at := w.cursorLine()
		w.keys("esc")
		w.wantNot("find  ")
		if w.cursorLine() != at {
			t.Error("the end of the search moved the cursor")
		}
		// It begins with the same words, which the next text takes the place of.
		w.keys("ctrl+f")
		w.want("find  quantity", "1/1")
		w.types("sum")
		w.want("find  sum ")
		w.keys("esc", "ctrl+f", "backspace")
		w.want("find  in cart.go")
	})
}

// TestFindFoldedOnlyOnEnter leaves the folds alone while the words are typed.
func TestFindFoldedOnlyOnEnter(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("ctrl+f")
		w.types("line 7")
		w.want("⋯ 20 unmodified lines", " 1 ")
		w.keys("enter")
		w.wantNot("⋯ 20 unmodified lines")
		if l := w.cursorLine(); !strings.Contains(l, "// line 7") {
			t.Errorf("the cursor is on %q", l)
		}
		w.want("1/1")
	})
}

// TestBarAndMouse has the lines above the bar work as always, and the bar take
// nothing of what is pressed.
func TestBarAndMouse(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("ctrl+f")
		w.types("sum")
		w.clickOn("func (c *Cart) Remove")
		w.want("find  sum")
		if l := w.cursorLine(); !strings.Contains(l, "Remove") {
			t.Errorf("the cursor is on %q", l)
		}
		w.clickOn("enter next")
		if l := w.cursorLine(); strings.Contains(l, "Remove") {
			t.Errorf("the cursor is still on %q", l)
		}
		x, y := w.at("sum  ")
		w.click(x, y)
		w.keys("x")
		w.want("find  xsum")
		w.clickOn("esc close")
		w.wantNot("find  xsum")

		// Another file is searched for the same words, and what has no lines ends
		// it.
		w.keys("ctrl+f")
		w.types("go")
		w.clickOn("go.mod")
		w.want("find  go", "/2")
		w.keys("esc", "tab", ":")
		w.want("line  a number")
		w.clickOn("go 1.26")
		w.clickOn("go 1.26")
		w.wantNot("line  a number")
		w.want("save") // the second press began a comment
	})
}

// TestFieldStays has the bar come and stay without any lines, since the letters
// that follow would send the comments or quit.
func TestFieldStays(t *testing.T) {
	t.Parallel()
	bin := changed("a.bin", "a\n", "b\n")
	bin.Skip = 1
	for _, c := range []struct{ open, name string }{{"ctrl+f", "find  "}, {":", "line  "}} {
		in(t, 170, 40, nil, func(w *world) {
			still := func(when, text string) {
				t.Helper()
				if w.quit || w.m.out.busy() || w.m.set.Len() != 1 || w.m.bar == nil {
					t.Fatalf("%s: quit %v, sends %v, %d comments, the bar is %v", when, w.quit, w.m.out.busy(), w.m.set.Len(), w.m.bar)
				}
				w.want(c.name + text)
			}
			w.files(shop()...)
			w.keys("c")
			w.types("kept")
			w.keys("enter", c.open)
			w.files() // the agent has committed everything
			w.types("sq")
			w.want("no lines here")
			if c.open == ":" {
				still("nothing changed", "a number")
			} else {
				still("nothing changed", "sq")
			}
			w.files(shop()...)
			w.wantNot("no lines here")
			w.keys("enter", "esc")
			w.files(bin)
			w.keys(c.open)
			w.types("sq")
			w.want("no lines here")
			still("a binary file", "")
			w.keys("esc")
			w.files()
			w.keys(c.open)
			w.types("sq")
			w.want("no lines here")
			still("no file", "")
			w.keys("esc")
			w.wantNot(c.name)

			// With the list in focus they are about the file beside it.
			w.files(shop()...)
			w.keys("tab", c.open)
			w.types("sq")
			still("the list", "")
		})
		// The list of a narrow screen is a popup.
		in(t, 50, 40, nil, func(w *world) {
			w.files(shop()...)
			w.keys("z", c.open)
			w.types("sq")
			w.want(c.name)
		})
	}
	in(t, 50, 40, nil, func(w *world) {
		w.library()
		w.files(shop()...)
		w.keys("z", "/")
		w.types("sq")
		w.want("› sq")
	})
}

// TestRefusedComment drops what was typed for a comment that cannot be written.
func TestRefusedComment(t *testing.T) {
	t.Parallel()
	bin := changed("a.bin", "a\n", "b\n")
	bin.Skip = 1
	const refused = "no lines to comment on here"
	for name, c := range map[string]struct {
		files []changes.File
		keys  []string
	}{
		"c without files":     {nil, []string{"c"}},
		"enter without files": {nil, []string{"enter"}},
		"c on a binary":       {[]changes.File{bin}, []string{"c"}},
		"enter on a binary":   {[]changes.File{bin}, []string{"enter"}},
		"c in the list":       {[]changes.File{bin}, []string{"tab", "c"}},
	} {
		in(t, 170, 40, nil, func(w *world) {
			w.files(shop()...)
			w.keys("c")
			w.types("kept")
			w.keys("enter")
			w.files(c.files...)
			w.pass(time.Second)
			w.keys(c.keys...)
			for range 3 {
				w.pass(messageTime - time.Second) // it stays for as long as one types
				w.types("sq 2d")
				w.want(refused)
			}
			if w.quit || w.m.out.busy() || w.m.tab != changesTab || w.m.set.Len() != 1 || len(w.rex.got()) > 0 {
				t.Errorf("%s: quit %v, sends %v, tab %v", name, w.quit, w.m.out.busy(), w.m.tab)
			}
			w.pass(messageTime)
			w.wantNot(refused)
			w.keys("2")
			if w.m.tab != filesTab {
				t.Errorf("%s: keys do not work once the message is gone", name)
			}
			w.keys("1")
			w.pass(time.Second)
			w.keys(c.keys...)
			w.keys("esc", "2")
			if w.m.tab != filesTab {
				t.Errorf("%s: keys do not work after esc", name)
			}
			w.keys("1")
			w.pass(time.Second)
			w.keys(c.keys...)
			w.clickOn("rexiew")
			w.keys("2")
			if w.m.tab != filesTab {
				t.Errorf("%s: keys do not work after a press", name)
			}
		})
	}
	// A comment that is still looked for refuses too, and in the list c is for
	// the line of the diff.
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("c")
		w.types("kept")
		w.keys("enter")
		id := w.m.set.List(nil)[0].ID
		w.m.lost[id] = true
		w.keys("c")
		w.types("sq")
		w.want("just being placed")
		if w.quit || w.m.out.busy() {
			t.Error("the letters did something")
		}
		delete(w.m.lost, id)
		w.keys("c") // it says to try again
		w.want("│ kept ", "save · cancel")
		w.keys("esc", "g", "j", "j", "tab", "c")
		w.types("from the list")
		w.want("│ from the list ")
	})
	in(t, 50, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("z", "c")
		w.types("sq")
		w.want("│ sq ")
	})
}

// TestHeldRefused drops them too when they were held along with the c.
func TestHeldRefused(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.keys("c", "q", "2")
		w.files()
		w.want("no lines to comment on here")
		if w.quit || w.m.tab != changesTab {
			t.Errorf("quit %v, tab %v", w.quit, w.m.tab)
		}
	})
}

func TestNoLinesScreen(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 12, nil, func(w *world) {
			w.files()
			w.keys("ctrl+f")
			w.types("sq")
			golden(t, fmt.Sprintf("find-no-lines-%d", width), w.text())
		})
	}
}

// TestFieldWhileLoading holds what is typed for a field, q too.
func TestFieldWhileLoading(t *testing.T) {
	t.Parallel()
	for _, open := range []string{"/", "ctrl+f", "c", "B"} {
		in(t, 170, 40, nil, func(w *world) {
			w.library()
			w.keys("j", open, "q", "s")
			if w.quit {
				t.Errorf("q after %s quit", open)
			}
			w.files(shop()...)
			w.pass(time.Second)
			w.want("qs")
		})
	}
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.wait = 5 * time.Second
		w.keys("f", "c", "q")
		w.pass(time.Second)
		w.want("Loading the file…")
		w.types("uick")
		if w.quit {
			t.Error("a letter of a comment quit")
		}
		w.pass(10 * time.Second)
		w.want("│ quick ")
		w.keys("enter", "f")
		w.pass(time.Second)
		w.want("Loading the file…")
		w.keys("c", "q")
		w.pass(10 * time.Second)
		w.want("│ q ")
	})
	// A file that takes long says so in the pane, and the bar waits for it.
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.wait = 5 * time.Second
		w.keys("f")
		w.pass(time.Second)
		w.want("Loading the file…")
		w.keys(":", "1")
		w.want("line  1", "loading…")
		w.keys("enter")
		w.want("still loading", "line  1")
		w.pass(10 * time.Second)
		w.keys("enter")
		w.wantNot("line  1")
	})
}

func TestGoToLineBar(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		on := func(after, want string) {
			t.Helper()
			w.wantNot("esc close")
			if l := w.cursorLine(); !strings.Contains(l, want) {
				t.Errorf("after %s the cursor is on %q, want %q", after, l, want)
			}
		}
		w.keys(":")
		w.want("line  a number, or $ for the last", "1-46")
		w.keys("x", "4", "-", "1", "q")
		w.want("line  41 ", "enter go")
		w.keys("enter")
		on("41", "41 +")
		w.keys(":")
		w.types("7") // which is folded away
		w.keys("enter")
		on("7", "// line 7")
		w.keys(":")
		w.keys(strings.Split("1234567890123456789012", "")...)
		w.want("the last line is 46")
		w.keys("enter")
		on("a number past the end", "46 + }")
		w.keys(":")
		w.types("0")
		w.keys("enter")
		on("0", "package cart")
		w.keys(":")
		w.keys("1", "2", "$")
		w.want("line  $ ")
		w.keys("enter")
		on("$", "46 + }")
		for _, c := range []struct{ paste, want string }{
			{":31\n", "31 +"}, {"L25", "25  25"}, {"２６", "26  26"}, {"(27)", "27  27"},
		} {
			w.keys(":")
			w.send(tea.PasteMsg{Content: c.paste})
			w.keys("enter")
			on("the paste of "+c.paste, c.want)
		}
		w.keys(":")
		w.send(tea.PasteMsg{Content: "a b"})
		w.want("a number, or $")
		w.types("3")
		w.keys("esc")
		on("esc", "27  27")
	})
}

func TestSearchFiles(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.files(shop()...)
		w.finder().slow = time.Second // a large repository
		w.keys("/")
		w.want("search", "a file name, or a file", "files 4 ", "cart_test.go", "+14 -2")
		w.wantNot("LICENSE")
		w.pass(time.Second)
		w.want("files 9 ", "LICENSE", "internal/tax/rate.go")
		w.types("cart.go:31")
		w.want("files 3 ", "line 31", "sum += it.Price * it.Qty")
		w.keys("enter")
		w.wantNot("search ─")
		if l := w.cursorLine(); !strings.Contains(l, "31 +") {
			t.Errorf("the cursor is on %q", l)
		}
		// It is there as it was, and what is typed takes the place of the words.
		w.keys("/")
		w.want("cart.go:31", "line 31")
		w.types("gomod")
		w.pass(time.Second)
		w.want("› gomod", "files 1 ")
		w.keys("enter")
		w.want("module shop", "go.mod  +1 -1")
	})
}

// TestOpenByNameGoesBack keeps the place one was at in a file.
func TestOpenByNameGoesBack(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.files(shop()...)
		w.toLine("return true")
		w.keys("/")
		w.types("go.mod")
		w.found()
		w.keys("enter", "/")
		w.types("cart.go")
		w.found()
		w.keys("enter")
		if l := w.cursorLine(); !strings.Contains(l, "return true") {
			t.Errorf("the cursor is on %q", l)
		}
	})
}

func TestSearchCode(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.files(shop()...)
		w.keys("/", "tab")
		w.want("text in any file")
		w.types("cart")
		w.want("searching…")
		w.found()
		w.want("code ", "cart/price.go", "package cart", "tab files")
		w.keys("down", "down", "down", "down", "down")
		w.types("x") // it searches anew
		w.found()
		w.want("no matches in the files as they are now", "nothing to show")
		w.keys("backspace")
		w.found()
		w.keys("backspace", "backspace", "backspace", "backspace")
		w.want("text in any file", "code 0")
		w.types("SKU ==")
		w.found()
		w.keys("enter")
		w.wantNot("search ─")
		if l := w.cursorLine(); !strings.Contains(l, "40 +         if it.SKU == sku") {
			t.Errorf("the cursor is on %q", l)
		}
		w.keys("ctrl+f")
		w.want("find  SKU ==", "1/1")
	})
}

// TestSearchOnce runs one search at a time, for the words that were typed last,
// and none after the popup is closed.
func TestSearchOnce(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.files(shop()...)
		f := w.finder()
		w.keys("/", "tab")
		w.keys("c", "a", "r", "t")
		w.found()
		if len(f.searched) != 1 || f.searched[0] != "cart" {
			t.Errorf("typing fast searched for %q", f.searched)
		}
		f.wait = time.Second
		w.types("s")
		w.pass(1500 * time.Millisecond)
		w.types("x")
		w.pass(1500 * time.Millisecond)
		if f.most != 1 || f.now != 1 {
			t.Errorf("%d searches ran at one time, %d now", f.most, f.now)
		}
		w.keys("esc")
		if f.now != 0 {
			t.Error("a search goes on after the popup was closed")
		}
		w.keys("/")
		w.found()
		w.click(1, 0) // outside of it
		if f.now != 0 {
			t.Error("a search goes on after a press outside")
		}
	})
}

// TestSearchStreams shows what is found while the search goes on, and lets enter
// be faster than the search.
func TestSearchStreams(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.files(shop()...)
		w.finder().wait = time.Second
		w.keys("/", "tab")
		w.types("cart")
		w.found()
		w.pass(3 * time.Second)
		w.want("package cart")
		w.wantNot("internal/tax")
		w.pass(8 * time.Second)
		w.want("internal/tax")
		// What a search before this one had on its way is for nobody.
		if p, ok := w.m.over.(*searchPopup); ok {
			n := len(p.hits)
			w.send(foundMsg{p: p, n: p.looks.n - 1, drop: t.Context(), found: foundPart{hits: p.hits[:1], ends: true}})
			if len(p.hits) != n {
				t.Error("an old search added to what was found")
			}
		}
		w.types(" had the item")
		w.want("internal/tax") // what was found stays until something else is
		w.keys("enter")
		w.found()
		w.pass(3 * time.Second)
		w.wantNot("search ─")
		if l := w.cursorLine(); !strings.Contains(l, "the cart had the item") {
			t.Errorf("the cursor is on %q", l)
		}
	})
}

func TestSearchMany(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.tree.files["many.txt"] = strings.Repeat("needle\n", 500)
		w.tree.files["long.txt"] = strings.Repeat("あ", 300) + "needle at the end\n"
		for i := range 60 {
			w.tree.files[fmt.Sprintf("many/%d.txt", i)] = ""
		}
		w.files(shop()...)
		w.keys("/")
		w.types("many")
		w.found()
		w.want("files 61 ", "more")
		w.keys("tab", "ctrl+u")
		w.types("needle")
		w.found()
		w.want("code 200+", "…", "needle at the end", " more")
	})
}

// TestSearchHostile has text that would do something to the terminal, in names
// and in lines.
func TestSearchHostile(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.tree.files["evil\x1b[2J\n.txt"] = "evil \x1b]52;c;aGk=\x07 \u202e\r text\n"
		w.files(shop()...)
		see := func() {
			t.Helper()
			w.found()
			w.want(`evil\x1b[2J\n.txt`)
			for _, l := range w.m.screen().lines {
				if strings.ContainsAny(l.Plain(), "\x1b\x07\r\n\u202e") {
					t.Fatalf("a control character is on the screen: %q", l.Plain())
				}
			}
		}
		w.keys("/")
		w.types("evil")
		see()
		w.keys("tab")
		see()
		w.want("text")
	})
}

func TestSearchFails(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.files(shop()...)
		w.finder().err = errors.New("no \x1b[31mroom")
		w.keys("/")
		w.types("LICENSE")
		w.found()
		w.want("could not list the files: no [31mroom")
		w.keys("tab")
		w.want("could not search: no [31mroom")
	})
}

func TestSearchMouse(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.tree.files["cart/cart.go"] = newCart + strings.Repeat("// more\n", 60)
		w.files(shop()...)
		w.keys("/")
		w.clickOn("code 0")
		w.types("package")
		w.found()
		w.clickOn("package tax")
		w.want("─ internal/tax/rate.go ─", "search ─")
		w.clickOn("files 0")
		w.want("no files match")
		w.keys("ctrl+u")
		w.types("cart.go")
		w.found()
		x, y := w.at("package cart")
		w.send(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
		w.wantNot("package cart")
		w.keys("pgdown")
		w.wantNot("// line 5")
		w.keys("ctrl+u")
		w.types("cart")
		w.found()
		x, y = w.at("cart_test.go")
		w.send(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown})
		w.want("─ cart/cart_test.go ─")
		w.clickOn("cart_test.go")
		w.want("search ─")
		w.clickOn("cart_test.go")
		w.wantNot("search ─")
		w.want("cart/cart_test.go  +14 -0")
	})
}

// TestOpenersHoldWhatIsTyped keeps the words that come while the first file is
// still being read from being taken for keys.
func TestOpenersHoldWhatIsTyped(t *testing.T) {
	t.Parallel()
	for _, open := range []string{"/", "ctrl+f"} {
		in(t, 170, 40, nil, func(w *world) {
			w.library()
			w.wait = 100 * time.Millisecond
			w.keys(open, "r", "s", "x")
			w.files(shop()...)
			w.pass(100 * time.Millisecond)
			w.want(" rsx")
			if w.quit || w.read.asked != 0 {
				t.Errorf("after %s the letters were taken for keys", open)
			}
		})
	}
}

func TestOpenEditor(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		last := func(want edited) {
			t.Helper()
			if got := w.desk.files[len(w.desk.files)-1]; got != want {
				t.Errorf("the editor got %v, want %v", got, want)
			}
		}
		w.toLine("return true")
		w.keys("e")
		last(edited{inEditor{path: "cart/cart.go", line: 42}})
		w.want("opened cart/cart.go:42")
		w.toLine("sum += it.Price") // which was deleted
		w.keys("e")
		last(edited{inEditor{path: "cart/cart.go", line: 31}})
		w.clickOn("⋯ 20 unmodified")
		w.keys("h")
		w.keys("e")
		last(edited{inEditor{path: "cart/cart.go", line: 1}})

		w.desk.err = fmt.Errorf("open: %w", ErrFileGone)
		w.keys("e")
		w.want("cart/cart.go is gone")
		w.desk.err = errors.New("no \x1beditor")
		w.keys("e")
		w.want("editor: no editor")
		if w.desk.taken != 0 {
			t.Error("the terminal was given away")
		}

		w.desk.err, w.desk.run = nil, &handed{}
		w.keys("e")
		w.want("opened cart/cart.go:1")
		if w.desk.taken != 1 {
			t.Error("the editor did not get the terminal")
		}
		w.desk.run.err = errors.New("exit status 1")
		w.keys("e")
		w.want("editor: exit status 1")
	})
}

// TestEditorOnce opens one editor for a key that is held, and none for a letter
// of a comment.
func TestEditorOnce(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.desk.wait = time.Second
		w.keys("e", "e", "e")
		w.pass(time.Second)
		if n := len(w.desk.files); n != 1 {
			t.Errorf("%d editors were opened", n)
		}
		w.keys("c")
		w.types("else")
		w.pass(time.Second)
		if n := len(w.desk.files); n != 1 {
			t.Errorf("%d editors were opened by a comment", n)
		}
		w.want("else")
	})
}

// TestKeysForTheEditor drops what is typed until the editor is there.
func TestKeysForTheEditor(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.desk.wait, w.desk.run = time.Second, &handed{}
		w.keys("e", "c", "q", "d", "2")
		w.want("the editor is still opening")
		if w.quit || w.m.writing() || w.m.tab != changesTab {
			t.Errorf("quit %v, writing %v, tab %v", w.quit, w.m.writing(), w.m.tab)
		}
		w.pass(2 * time.Second)
		w.want("opened cart/cart.go")
		w.keys("c")
		w.types("works again")
		w.keys("enter")
		if w.desk.taken != 1 || w.m.set.Len() != 1 {
			t.Errorf("the terminal was given away %d times, and there are %d comments", w.desk.taken, w.m.set.Len())
		}

		// The mouse can begin something to write in meanwhile.
		w.keys("k", "e") // off the comment, which e is for there
		w.click(w.at("return true"))
		w.click(w.at("return true"))
		w.types("a draft")
		w.pass(2 * time.Second)
		w.want("a draft", "the editor is not opened")
		if w.desk.taken != 1 {
			t.Error("the editor took the terminal from a draft")
		}
		w.keys("esc", "k", "e")
		w.pass(2 * time.Second)
		if w.desk.taken != 2 {
			t.Error("the editor does not open any more")
		}
		w.keys("e")
		w.keys("ctrl+c")
		if !w.quit {
			t.Error("ctrl+c does not quit")
		}
	})
	// What was held along with it was for the editor too.
	in(t, 170, 40, nil, func(w *world) {
		w.keys("e", "c", "x")
		w.files(shop()...)
		if w.m.writing() || len(w.m.held) > 0 || len(w.desk.files) != 1 {
			t.Errorf("writing %v, held %v, opened %v", w.m.writing(), w.m.held, w.desk.files)
		}
	})
}

func TestEditorWithoutLines(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		f := changed("a.bin", "a\n", "b\n")
		f.Skip = 1
		w.files(f)
		w.keys("e")
		w.want("opened a.bin:1")
		w.files()
		w.keys("e")
		if n := len(w.desk.files); n != 1 {
			t.Errorf("an editor was opened without a file")
		}
	})
}
