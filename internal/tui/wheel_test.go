package tui

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/send"
)

func (w *world) wheel(x, y, by int) string {
	w.t.Helper()
	b := tea.MouseWheelDown
	if by < 0 {
		b = tea.MouseWheelUp
	}
	w.send(tea.MouseWheelMsg{X: x, Y: y, Button: b})
	return w.text()
}

// turned is one thing that the wheel can turn.
type turned struct {
	name string
	of   []string // the types that say what the wheel does there
	// open has it on the screen, and is on it a text that is in it at the start.
	open func(w *world)
	is   string
	// goes is the kind of it, when not all of it is in sight and when all is.
	goes, fits any
	narrow     int // 1 when it is only on a wide screen, 2 when only on a narrow one
	height     int // where not all is in sight, 16 when it is 0
}

func turnedOnes() []turned {
	list, page := listWheel(nil), textWheel(nil)
	files := func(w *world) { w.files(append(manyFiles(20), shop()...)...) }
	pull := func(w *world) {
		pr := shopPR()
		pr.Body = messageOf(strings.ReplaceAll(numbered("word", 30), "\n", "\n\n"))
		w.openPR(pr)
	}
	unsaved := func(w *world) {
		w.files(shop()...)
		w.conf.fail(&config.Unwritable{Path: w.conf.path, Err: fs.ErrPermission})
		w.keys(",")
		for range 6 {
			w.keys("right", "down")
		}
		w.keys("s")
		w.pass(messageTime)
	}
	return []turned{
		{name: "the diff", of: []string{"diffPlace"}, is: "text 3", goes: page, fits: list, open: func(w *world) {
			w.files(changed("a.txt", "", numbered("text", 40)))
		}},
		{name: "the files", of: []string{"listPlace"}, is: "f003.txt", goes: list, fits: list, narrow: 1, open: func(w *world) {
			files(w)
			w.keys("tab")
		}},
		{name: "all files", of: []string{"listPlace"}, is: "cart_test.go", goes: list, fits: list, narrow: 1, height: 9, open: func(w *world) {
			w.library()
			w.files(shop()...)
			w.keys("2", "tab")
		}},
		{name: "the files on a narrow screen", of: []string{"listPopup", "filesList"}, is: "f003.txt", goes: list, fits: list, narrow: 2, open: func(w *world) {
			files(w)
			w.keys("z")
		}},
		{name: "the text of the pull request", of: []string{"pullTextPlace"}, is: "word 2", goes: page, fits: page, height: 20, open: pull},
		{name: "what the forge keeps about it", of: []string{"pullInfoPlace"}, is: "Assignees", goes: page, fits: page, narrow: 1, open: pull},
		{name: "the list of the pull request on a narrow screen", of: []string{"listPopup", "pullList"}, is: "lint", goes: list, fits: list, narrow: 2, open: func(w *world) {
			pull(w)
			w.keys("z")
		}},
		{name: "the keys", of: []string{"keysPopup"}, is: "▾ the diff pane", goes: page, fits: page, open: func(w *world) {
			w.files(shop()...)
			w.keys("?")
		}},
		{name: "what's new", of: []string{"notesPopup"}, is: "New Features", goes: page, fits: page, open: func(w *world) {
			w.files(shop()...)
			w.keys("?", "w")
		}},
		{name: "the settings", of: []string{"settingsPopup"}, is: "diff.wrap", goes: list, fits: list, height: 12, open: func(w *world) {
			w.files(shop()...)
			w.keys(",")
		}},
		{name: "settings to be put in by hand", of: []string{"settingsPopup"}, is: "cannot be written", goes: page, fits: page, height: 15, open: unsaved},
		{name: "the bases", of: []string{"basesPopup"}, is: "feat/cart-total ", goes: list, fits: list, height: 10, open: func(w *world) {
			w.refs.set(func() {
				for i := range 9 {
					w.refs.branches = append(w.refs.branches, git.Branch{Name: fmt.Sprintf("topic/%02d", i)})
				}
			})
			scoped(w)
			w.keys("B")
		}},
		{name: "the commits", of: []string{"commitsPopup"}, is: "8d0e4b7", goes: list, fits: list, height: 8, open: func(w *world) {
			scoped(w)
			w.keys("G")
		}},
		{name: "the comments", of: []string{"commentsPopup"}, is: "note 1", goes: list, fits: list, height: 10, open: func(w *world) {
			w.files(shop()...)
			w.comments("sum := 0", "SKU ==", "Total()", "Remove(sku")
			w.keys("C")
		}},
		{name: "the agents", of: []string{"agentsPopup"}, is: "tab 1.", goes: list, fits: list, open: func(w *world) {
			w.files(shop()...)
			var many []send.Agent
			for i := range 20 {
				a := claude
				a.ID, a.Tab = fmt.Sprint(i), fmt.Sprintf("tab %d.", i)
				many = append(many, a)
			}
			w.agents(many...)
			w.writes("Total()", "here")
			w.keys("s")
			w.pass(lookFirst)
		}},
		{name: "the files found", of: []string{"searchPopup"}, is: "cart_test.go", goes: list, fits: list, open: func(w *world) {
			w.library()
			w.files(shop()...)
			w.keys("/")
			w.types("a")
			w.found()
		}},
		{name: "a file found", of: []string{"searchPopup"}, is: "// one more country", goes: page, fits: page, height: 24, open: func(w *world) {
			w.library()
			w.files(shop()...)
			w.keys("/")
			w.types("tables.go")
			w.found()
		}},
	}
}

// saysWheel are the types of this package that say what the wheel does, and those
// that are popups, by their names in the source. A pickList is a part of others.
func saysWheel(t *testing.T) map[string]bool {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	name := func(e ast.Expr) string {
		if s, ok := e.(*ast.StarExpr); ok {
			e = s.X
		}
		if i, ok := e.(*ast.Ident); ok {
			return i.Name
		}
		return ""
	}
	out := map[string]bool{}
	inside := map[string][]string{} // what is embedded in a type
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				if n.Recv == nil {
					break
				}
				results := n.Type.Results
				if n.Name.Name == "wheel" || n.Name.Name == "place" && results != nil && len(results.List) == 1 && name(results.List[0].Type) == "area" {
					out[name(n.Recv.List[0].Type)] = true
				}
			case *ast.TypeSpec:
				if s, ok := n.Type.(*ast.StructType); ok {
					for _, field := range s.Fields.List {
						if len(field.Names) == 0 {
							inside[n.Name.Name] = append(inside[n.Name.Name], name(field.Type))
						}
					}
				}
			}
			return true
		})
	}
	for more := true; more; {
		more = false
		for t, in := range inside {
			if !out[t] && slices.ContainsFunc(in, func(s string) bool { return out[s] }) {
				out[t], more = true, true
			}
		}
	}
	delete(out, "pickList")
	return out
}

// TestWheelEverywhere turns all there is to turn, with more than fits on the screen
// and with less. A new pane or popup fails it until it is in turnedOnes.
func TestWheelEverywhere(t *testing.T) {
	t.Parallel()
	said := map[string]bool{}
	for _, c := range turnedOnes() {
		for _, n := range c.of {
			said[n] = true
		}
	}
	if all := saysWheel(t); !maps.Equal(all, said) {
		t.Errorf("the wheel turns %v, and tried are %v", slices.Sorted(maps.Keys(all)), slices.Sorted(maps.Keys(said)))
	}
	for _, c := range turnedOnes() {
		for _, width := range []int{170, 50} {
			if c.narrow == 1 && width == 50 || c.narrow == 2 && width == 170 {
				continue
			}
			for _, tall := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%d/all in sight %v", c.name, width, tall), func(t *testing.T) {
					t.Parallel()
					height, kind := 150, c.fits
					if !tall {
						height, kind = max(c.height, 0), c.goes
						if height == 0 {
							height = 16
						}
					}
					in(t, width, height, nil, func(w *world) {
						c.open(w)
						x, y := w.at(c.is)
						w.tryWheel(c, x, y, tall, kind)
					})
				})
			}
		}
	}
}

func (w *world) tryWheel(c turned, x, y int, tall bool, kind any) {
	w.t.Helper()
	bare := func(v any) string {
		s := fmt.Sprintf("%T", v)
		return s[strings.LastIndexByte(s, '.')+1:]
	}
	// What is turned is what the case says it is.
	hit := w.m.screen().places.At(x, y)
	of := []string{bare(hit.Target)}
	if w.m.over != nil {
		of = []string{bare(w.m.over)}
		if l, ok := w.m.over.(listPopup); ok {
			of = append(of, bare(l.sideList))
		}
	}
	if !slices.Equal(of, c.of) {
		w.t.Fatalf("at %d,%d is %v and not %v:\n%s", x, y, of, c.of, w.text())
	}
	if got := bare(w.m.wheeledAt(hit)); got != bare(kind) {
		w.t.Fatalf("it is a %s and not a %s:\n%s", got, bare(kind), w.text())
	}
	if bare(kind) == "listWheel" {
		w.turnsList(x, y, tall)
	} else {
		w.turnsText(x, y, tall)
	}
}

// turnsList fails unless each step does what an arrow key does, to the last row and
// back.
func (w *world) turnsList(x, y int, tall bool) {
	w.t.Helper()
	// In some lists only the color tells of the chosen row.
	look := func() string { return w.m.screen().String() }
	row := func() string {
		r := []rune(strings.Split(w.text(), "\n")[y])
		return string(r[min(x, len(r)):min(x+6, len(r))])
	}
	up := func() {
		for last := ""; last != look(); {
			last = look()
			w.keys("up")
		}
	}
	up()
	first, screens := row(), []string{look()}
	for {
		w.keys("down")
		if s := look(); s != screens[len(screens)-1] {
			screens = append(screens, s)
			continue
		}
		break
	}
	if len(screens) < 4 {
		w.t.Fatalf("there are only %d rows to choose:\n%s", len(screens), w.text())
	}
	if moved := row() != first; moved == tall {
		w.t.Fatalf("all in sight is to be %v, and the rows moved is %v:\n%s", tall, moved, w.text())
	}
	up()
	focus := w.m.listFocused()
	turn := func(by, want int) {
		w.t.Helper()
		w.wheel(x, y, by)
		if look() != screens[want] {
			w.t.Fatalf("%d steps of the wheel do not come to row %d, as the arrows do:\n%s", by, want, w.text())
		}
	}
	end := len(screens) - 1
	turn(-1, 0)
	for n := range end {
		turn(1, n+1)
	}
	turn(1, end)
	// Going back the rows in sight can be others, as they are with the arrows.
	for range end {
		w.wheel(x, y, -1)
	}
	if look() != screens[0] || w.m.listFocused() != focus {
		w.t.Fatalf("it does not come back, or the focus went:\n%s", w.text())
	}
}

// turnsText fails unless a step scrolls by wheelRows, to the end and back, and does
// nothing when all is in sight.
func (w *world) turnsText(x, y int, tall bool) {
	w.t.Helper()
	at, _ := w.m.diff.Cursor()
	first := w.text()
	if w.wheel(x, y, -1) != first {
		w.t.Fatalf("it goes past the start:\n%s", w.text())
	}
	next := w.wheel(x, y, 1)
	if tall {
		if next != first {
			w.t.Fatalf("all is in sight, and it moved:\n%s\nto\n%s", first, next)
		}
		return
	}
	part := func(s string, y int) string {
		r := []rune(strings.Split(s, "\n")[y])
		return string(r[min(x, len(r)):min(x+6, len(r))])
	}
	if from, to := part(first, y+wheelRows), part(next, y); next == first || from != to {
		w.t.Fatalf("%q was %d rows below, and there is %q now:\n%s\nto\n%s", from, wheelRows, to, first, next)
	}
	if w.wheel(x, y, -1) != first {
		w.t.Fatalf("it does not come back:\n%s", w.text())
	}
	last := first
	for {
		now := w.wheel(x, y, 1)
		if now == last {
			break
		}
		last = now
	}
	if now, _ := w.m.diff.Cursor(); now != at {
		w.t.Errorf("the cursor went from %+v to %+v", at, now)
	}
}

// TestWheelBesideFocus goes from file to file in a list without the focus, past the
// folders, and leaves the focus where it is. In the PR tab it scrolls what is
// under it.
func TestWheelBesideFocus(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		x, y := w.at("go.mod")
		shows := func(path string) {
			w.t.Helper()
			if w.m.shown.Path != path || w.m.inList {
				w.t.Fatalf("%q is shown, not %q; the list has the focus: %v\n%s", w.m.shown.Path, path, w.m.inList, w.text())
			}
		}
		shows("cart/cart.go")
		w.wheel(x, y, -1) // the folder is above it
		shows("cart/cart.go")
		w.wheel(x, y, 1)
		shows("cart/cart_test.go")
		// Folded, it is passed over.
		w.keys("tab", "h", "tab")
		w.wheel(x, y, 1)
		shows("go.mod")
		w.wheel(x, y, 1)
		w.wheel(x, y, 1)
		shows("README.md")

		// With the focus a folder is a row as any other.
		w.keys("tab")
		w.wheel(x, y, -1)
		w.wheel(x, y, -1)
		if !w.m.list.OnFolder() || w.m.shown.Path != "go.mod" {
			t.Errorf("the cursor is not on the folder, and %s is shown", w.m.shown.Path)
		}
	})
	in(t, 170, 40, nil, func(w *world) {
		// Where the information is, the text and what is chosen in it stay.
		w.openPR(shopPR())
		w.toThread("cart.go:31")
		w.send(tea.WindowSizeMsg{Width: 170, Height: 12})
		text := func() string { return plain(w.m.pr.pane.BodyView().Lines) }
		was := text()
		x, y := w.at("Assignees")
		w.wheel(x, y, 1)
		if _, now := w.at("Assignees"); now != y-wheelRows || text() != was || w.prName() != "cart.go:31" {
			t.Errorf("it is in row %d and was in %d, and %s is chosen:\n%s", now, y, w.prName(), w.text())
		}
	})
}

// TestWheelReadsTheLast turns past several files while each takes long to be read.
func TestWheelReadsTheLast(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		var files []changes.File
		for i := range 20 { // none is known because another is the same
			files = append(files, changed(fmt.Sprintf("f%03d.txt", i), "", numbered(fmt.Sprint("new ", i), 3)))
		}
		w.files(files...)
		x, y := w.at("f003.txt")
		w.wait = 300 * time.Millisecond
		for range 9 {
			w.wheel(x, y, 1)
			// The one after that is read ahead.
			if got := w.m.shown.Path; got > "f001.txt" {
				t.Fatalf("%s is shown on the way", got)
			}
		}
		w.pass(w.wait)
		if got := w.m.shown.Path; got != "f009.txt" {
			t.Errorf("%s is shown", got)
		}
	})
}

// TestWheelKeepsWhatIsWritten scrolls and does nothing else while something is
// written, or typed for lines that are still to come, or held by the mouse.
func TestWheelKeepsWhatIsWritten(t *testing.T) {
	t.Parallel()
	const first = "f000.txt"
	for name, begin := range map[string]func(w *world){
		"written": func(w *world) {
			w.keys("c")
			w.types("why")
		},
		"typed early": func(w *world) {
			w.wait = time.Second
			w.keys("n", "N", "n", "c")
			w.types("why")
		},
		"dragged": func(w *world) {
			x, y := w.at("new 1")
			w.press(x, y)
			w.dragTo(x+4, y)
		},
	} {
		t.Run(name, func(t *testing.T) {
			in(t, 170, 14, nil, func(w *world) {
				w.files(manyFiles(20)...)
				begin(w)
				file, at := w.m.chosen.Path, w.m.diff.LineNow()
				x, y := w.at("f003.txt")
				w.wheel(x, y, 1)
				w.wantNot("  A " + first)
				w.want("f012.txt")
				w.wheel(20, 5, 1)
				if w.m.chosen.Path != file || w.m.diff.LineNow() != at {
					t.Errorf("%s is shown at line %d, not %s at %d", w.m.chosen.Path, w.m.diff.LineNow(), file, at)
				}
				if name == "dragged" {
					return
				}
				w.pass(3 * time.Second)
				if c, ok := w.m.diff.Writing(); !ok || c.Text != "why" {
					t.Errorf("%q is being written, %v:\n%s", c.Text, ok, w.text())
				}
			})
		})
	}
}

// TestWheelStretches has the lines chosen from the keyboard go on with the wheel.
func TestWheelStretches(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(changed("a.txt", "", numbered("new", 9)))
		w.keys("v")
		x, y := w.at("new 5")
		w.wheel(x, y, 1)
		w.wheel(x, y, 1)
		if c, ok := w.m.diff.Chosen(); !ok || c.From != 0 || c.To != 2 {
			t.Errorf("chosen are %+v, %v", c, ok)
		}
	})
}

// TestWheelEndsWait turns the wheel between the two presses, or keys, of something
// that is asked for twice.
func TestWheelEndsWait(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.comments("sum := 0", "SKU ==")
		w.keys("C", "d")
		w.want("d again to delete")
		x, y := w.at("note 1")
		w.wheel(x, y, -1)
		w.wantNot("again to delete")
		w.keys("d")
		w.want("d again to delete", "Comments (2)")
		w.keys("esc", "esc")
		w.pass(wheelPause)

		w.clickOn("s send to agent")
		w.want("tap again")
		x, y = w.at("go.mod")
		w.wheel(x, y, 1)
		w.wantNot("tap again")
		w.keys("Q")
		w.wheel(x, y, -1)
		w.keys("Q")
		if w.quit {
			t.Error("the wheel is no other thing to do than to quit")
		}
	})
	// A comment in a file that is all in sight.
	in(t, 170, 40, nil, func(w *world) {
		w.files(changed("a.txt", "", numbered("new", 9)))
		w.comments("new 3")
		w.keys("d")
		w.want("d again to delete")
		x, y := w.at("new 5")
		w.wheel(x, y, 1)
		w.wantNot("again to delete")
		w.wheel(x, y, -1)
		w.keys("d")
		if w.m.set.Len() != 1 {
			t.Error("one d deleted a comment")
		}
	})
	in(t, 50, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("z")
		x, y := w.at("go.mod")
		w.click(x, y)
		w.want("tap again to open")
		w.wheel(x, y, 1)
		w.wantNot("tap again")
		w.click(x, y)
		w.want("tap again to open")
	})
	// The second click opens what is chosen, which the wheel changed.
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.files(shop()...)
		w.keys("/")
		w.types("cart")
		w.found()
		x, y := w.at("cart/cart_test.go")
		w.click(x, y)
		w.wheel(x, y, 1)
		w.click(x, y)
		w.want("search ─")
	})
}

// TestWheelRunsOut has a wheel that goes on by itself once a popup is closed, or
// opened. It is not for what comes in sight then, until it was still for a moment.
func TestWheelRunsOut(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.comments("sum := 0", "SKU ==")
		list, y := w.at("cart_test.go")
		w.keys("C")
		w.wheel(list, y, -1)
		w.keys("enter")
		w.want("cart/cart.go  +")
		at := w.text()
		for range 5 {
			w.pass(wheelPause / 2)
			if got := w.wheel(list, y, 1); got != at {
				t.Fatalf("the wheel that runs out goes on in the list of files:\n%s", got)
			}
		}
		w.pass(wheelPause)
		w.wheel(list, y, 1)
		w.want("cart/cart_test.go  +")

		// The other way round it does not move what is chosen in the popup.
		w.keys("C")
		was := w.text()
		if got := w.wheel(list, y, 1); got != was {
			t.Errorf("the wheel that runs out goes on in the popup:\n%s", got)
		}
		w.pass(wheelPause)
		if got := w.wheel(list, y, 1); got == was {
			t.Error("the wheel does nothing in the popup")
		}
	})
}
