package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/git"
)

func stacks(o *Options) { o.Settings.Diff.Files = config.FilesAll }

// inStack runs f with files one below another.
func inStack(t *testing.T, w, h int, f func(w *world), files ...changes.File) {
	t.Helper()
	t.Parallel()
	in(t, w, h, stacks, func(w *world) {
		w.files(files...)
		if !w.m.inStack() {
			t.Fatal("the files are not one below another")
		}
		f(w)
	})
}

// fives are files of five lines each, few enough to be in sight together.
func fives(names ...string) []changes.File {
	var out []changes.File
	for _, n := range names {
		out = append(out, changed(n, "", numbered(n+" line", 5)))
	}
	return out
}

// spotNow is where the cursor is, as a.go for the heading of a file and a.go:3 for a
// line of it.
func (w *world) spotNow() string {
	if w.m.onHeading() {
		return w.m.chosen.Path
	}
	c, _ := w.m.diff.Cursor()
	return fmt.Sprintf("%s:%d", w.m.chosen.Path, max(c.New, c.Old))
}

func (w *world) wantSpot(what, want string) {
	w.t.Helper()
	if got := w.spotNow(); got != want {
		w.t.Fatalf("%s: the cursor is on %s, want %s\n%s", what, got, want, w.text())
	}
	if l, _ := w.m.list.Shown(); !strings.HasPrefix(want, l.Path) {
		w.t.Fatalf("%s: the cursor is on %s, and the list shows %s", what, want, l.Path)
	}
}

func TestStackScreens(t *testing.T) {
	t.Parallel()
	with := func(change func(*config.Settings)) func(*Options) {
		return func(o *Options) { stacks(o); change(&o.Settings) }
	}
	down := func(w *world) { w.keys("pgdown") }
	for _, tt := range []struct {
		name   string
		w, h   int
		change func(*Options)
		do     func(*world)
	}{
		{"stack-170", 170, 44, stacks, nil},
		{"stack-124", 124, 40, stacks, nil},
		{"stack-50", 50, 50, stacks, nil},
		{"stack-below-170", 170, 44, stacks, down}, // a heading stays at the top
		{"stack-below-50", 50, 50, stacks, down},
		{"stack-folded-124", 124, 30, stacks, func(w *world) { w.keys("Z", "j") }},
		{"stack-folded-50", 50, 30, stacks, func(w *world) { w.keys("Z", "j") }},
		{"stack-writing-124", 124, 40, stacks, func(w *world) { w.keys("f"); w.keys("c"); w.types("why?") }},
		{"stack-no-frame", 100, 30, with(func(s *config.Settings) { s.Panes.Frame = config.FrameNone }), nil},
		{"stack-square-split", 200, 40, with(func(s *config.Settings) {
			s.Panes.Frame, s.Diff.View = config.FrameSquare, config.ViewSplit
		}), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in(t, tt.w, tt.h, tt.change, func(w *world) {
				w.files(market()...)
				if tt.do != nil {
					tt.do(w)
				}
				golden(t, tt.name, w.text())
			})
		})
	}
}

func TestStackStepsOverEnds(t *testing.T) {
	inStack(t, 124, 40, func(w *world) {
		w.wantSpot("at first", "a.go:1")
		for _, s := range []struct{ key, want string }{
			{"k", "a.go"}, {"k", "a.go"}, {"j", "a.go:1"}, {"j", "a.go:2"}, {"j", "a.go:3"}, {"j", "a.go:4"}, {"j", "a.go:5"},
			{"j", "b.go"}, {"j", "b.go:1"}, {"k", "b.go"}, {"k", "a.go:5"}, {"j", "b.go"},
			// A folded file has only its heading.
			{"h", "b.go"}, {"j", "c.go"}, {"k", "b.go"}, {"k", "a.go:5"}, {"j", "b.go"}, {"l", "b.go"}, {"j", "b.go:1"},
			// In a file one was in before, the cursor is where it was.
			{"f", "c.go:1"}, {"f", "a.go:5"}, {"F", "c.go:1"}, {"j", "c.go:2"},
		} {
			w.keys(s.key)
			w.wantSpot(s.key, s.want)
		}
		w.keys("j", "j", "j", "j", "j")
		w.wantSpot("at the end", "c.go:5")
	}, fives("a.go", "b.go", "c.go")...)
}

// TestStackKeepsTheCursorInSight scrolls, and writes a comment on what is there.
func TestStackKeepsTheCursorInSight(t *testing.T) {
	inStack(t, 124, 14, func(w *world) {
		for range 5 {
			w.wheel(20, 6, 1)
		}
		file := w.m.chosen.Path
		if file == "a.go" || w.m.onHeading() {
			t.Fatalf("the cursor stays on %s", w.spotNow())
		}
		w.keys("c")
		w.types("here")
		w.want("here", file)
		w.keys("enter")
		if i := w.m.set.List(nil); len(i) != 1 || i[0].Place.Path != file || !strings.HasPrefix(i[0].Code.Rows[0].Text, file) {
			t.Fatalf("the comment is on %+v, and was written on %s", i, file)
		}
	}, fives("a.go", "b.go", "c.go", "d.go", "e.go", "f.go")...)
}

// TestStackPress presses in a file that the cursor is not in, and on headings.
func TestStackPress(t *testing.T) {
	inStack(t, 124, 40, func(w *world) {
		w.clickOn("c.go line 3")
		w.wantSpot("a line", "c.go:3")
		_, y := w.at("▾ b.go")
		w.clickOn("▾ b.go")
		w.wantSpot("a heading", "b.go")
		w.wantNot("b.go line")
		if _, now := w.at("▸ b.go"); now != y {
			t.Errorf("the heading went from row %d to %d", y, now)
		}
		w.clickOn("▸ b.go")
		w.want("b.go line 3")
	}, fives("a.go", "b.go", "c.go")...)
}

// TestStackLeavesNoComment writes in one file and goes to another in every way there
// is: what was written is saved, on its file.
func TestStackLeavesNoComment(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(w *world){
		"a line of another file": func(w *world) { w.clickOn("c.go line 3") },
		"the heading of another": func(w *world) { w.clickOn("▾ c.go") },
		"its own heading":        func(w *world) { w.clickOn("▾ a.go") },
		"the list": func(w *world) {
			x, y := 0, 0
			for _, p := range w.m.screen().places {
				if _, ok := p.Target.(listPlace); ok && p.H == 1 {
					x, y = p.X+2, p.Y
				}
			}
			w.click(x, y)
		},
		"another tab":   func(w *world) { w.clickOn("2 Files") },
		"another scope": func(w *world) { w.clickOn("branch") },
	} {
		t.Run(name, func(t *testing.T) {
			inStack(t, 124, 40, func(w *world) {
				w.keys("j", "c")
				w.types("mine")
				leave(w)
				if w.m.writing() {
					t.Fatal("it is still written")
				}
				if i := w.m.set.List(nil); len(i) != 1 || i[0].Text != "mine" || i[0].Place.Path != "a.go" {
					t.Fatalf("the comments are %+v", i)
				}
			}, fives("a.go", "b.go", "c.go")...)
		})
	}
}

// TestStackChoosesInOneFile has the lines for a comment end where their file does.
func TestStackChoosesInOneFile(t *testing.T) {
	inStack(t, 124, 40, func(w *world) {
		w.keys("j", "j", "v")
		for range 9 {
			w.keys("j")
		}
		w.wantSpot("stretched", "a.go:5")
		w.want("comment on 3 lines")
		w.keys("pgdown", "pgdown")
		w.want("comment on 3 lines")
		w.keys("esc", "j")
		w.wantSpot("let go", "b.go")
	}, fives("a.go", "b.go", "c.go")...)
}

// TestStackStaysWhereItIs changes files around the cursor: its line stays at its row
// of the screen.
func TestStackStaysWhereItIs(t *testing.T) {
	inStack(t, 124, 20, func(w *world) {
		w.keys("f", "f", "j", "j")
		w.wantSpot("before", "c.go:3")
		_, y := w.at("c.go line 3")
		same := func(what string) {
			t.Helper()
			if _, now := w.at("c.go line 3"); now != y {
				t.Fatalf("%s: the line went from row %d to %d\n%s", what, y, now, w.text())
			}
			w.wantSpot(what, "c.go:3")
		}
		files := fives("a.go", "b.go", "c.go", "d.go", "e.go")
		files[0] = changed("a.go", "", numbered("a.go line", 40))
		w.files(files...)
		same("one above is longer")
		w.files(files[1:]...)
		same("one above is gone")
		w.files(append(fives("Aa.go"), files[1:]...)...)
		same("a new one is above")
		w.files(files[1:3]...)
		w.wantSpot("those below are gone", "c.go:3")
		w.files(files[1])
		w.wantSpot("it is gone itself", "b.go:1")
		w.files()
		w.want("No uncommitted changes")
		w.files(files...)
		w.wantSpot("they are back", "b.go:1")
	}, fives("a.go", "b.go", "c.go", "d.go", "e.go")...)
}

func TestStackFoldsAll(t *testing.T) {
	inStack(t, 124, 20, func(w *world) {
		w.keys("f", "j", "j")
		w.keys("Z")
		w.wantSpot("folded", "b.go")
		w.want("▸ a.go", "▸ b.go", "▸ c.go")
		w.wantNot("▾ a.go", "line 1")
		// They stay so in another scope and tab, and when they change.
		w.keys("2", "1")
		w.files(fives("a.go", "b.go", "c.go", "d.go")...)
		w.want("▸ a.go", "▸ c.go", "▾ d.go")
		w.keys("Z") // one is open
		w.want("▸ d.go")
		w.keys("Z")
		w.want("▾ b.go", "b.go line 1")
		w.wantSpot("open", "b.go")
	}, fives("a.go", "b.go", "c.go")...)
}

// TestStackGoesToAComment goes from the list of comments to one in a folded file.
func TestStackGoesToAComment(t *testing.T) {
	inStack(t, 124, 20, func(w *world) {
		w.keys("j", "j", "c")
		w.types("look here")
		w.keys("enter")
		w.keys("Z")
		w.keys("j", "j")
		w.wantSpot("elsewhere", "c.go")
		w.keys("C", "enter")
		w.want("look here", "a.go line 3")
		if c, ok := w.m.diff.Cursor(); !ok || c.Comment == "" || w.m.shown.Path != "a.go" || w.m.onHeading() {
			t.Errorf("the cursor is not on the comment: %s", w.spotNow())
		}
	}, fives("a.go", "b.go", "c.go")...)
}

// TestStackFindsOn has the file go in which one types what to find: the next letter
// is still text.
func TestStackFindsOn(t *testing.T) {
	inStack(t, 124, 20, func(w *world) {
		w.keys("ctrl+f")
		w.types("lin")
		w.files(fives("b.go", "c.go")...)
		w.types("e 4")
		if w.m.bar == nil {
			t.Fatal("the bar is closed")
		}
		w.wantSpot("found", "b.go:4")
	}, fives("a.go", "b.go", "c.go")...)
}

// TestStackReadsWhatIsSeen has files that take long to be read: only those around
// what is in sight are, and a folded one never.
func TestStackReadsWhatIsSeen(t *testing.T) {
	var names []string
	for i := range 60 {
		names = append(names, fmt.Sprintf("f%02d.go", i))
	}
	inStack(t, 124, 20, func(w *world) {
		read := func() (n int) {
			for _, f := range w.m.stack.files {
				if f.read() {
					n++
				}
			}
			return n
		}
		if n := read(); n < 3 || n > 12 {
			t.Fatalf("%d files are read for the first screen", n)
		}
		w.keys("Z")
		was := read()
		w.keys("pgdown", "pgdown", "pgdown")
		if n := read(); n > was {
			t.Fatalf("%d folded files were read", n-was)
		}
		w.wantSpot("below", w.m.chosen.Path)
	}, fives(names...)...)
}

// TestStackBar drags the thumb of the scrollbar over all files.
func TestStackBar(t *testing.T) {
	inStack(t, 124, 20, func(w *world) {
		b := w.scrollbars()[0]
		w.send(tea.MouseClickMsg{X: b.x, Y: b.top, Button: tea.MouseLeft})
		w.dragTo(b.x, 60)
		w.want("f.go line 5")
		w.dragTo(b.x, 0)
		w.want("a.go line 1")
		w.send(tea.MouseReleaseMsg{X: b.x, Y: 0, Button: tea.MouseLeft})
	}, fives("a.go", "b.go", "c.go", "d.go", "e.go", "f.go")...)
}

// TestStackWheel turns the wheel over a heading and over the scrollbar, which do as
// the lines do.
func TestStackWheel(t *testing.T) {
	inStack(t, 124, 20, func(w *world) {
		for _, at := range []string{"b.go ─", "a.go line 3"} {
			was := w.m.stack.top()
			x, y := w.at(at)
			w.wheel(x, y, 1)
			if now := w.m.stack.top(); now != was+wheelRows {
				t.Errorf("over %q it went from row %d to %d", at, was, now)
			}
			w.wheel(x, y, -1)
		}
		b := w.scrollbars()[0]
		if w.wheel(b.x, b.top+2, 1); w.m.stack.top() != wheelRows {
			t.Errorf("over the scrollbar it went to row %d", w.m.stack.top())
		}
	}, fives("a.go", "b.go", "c.go", "d.go", "e.go")...)
}

// late has files come that take a while to be prepared, and goes on before they are.
func (w *world) late(files ...changes.File) {
	w.t.Helper()
	w.wait = 300 * time.Millisecond
	w.now(files...)
	w.whole(files...)
	w.read.answers <- changes.Update{State: &changes.State{Files: files}, Changed: true}
	w.settle()
}

// TestStackHoldsWhatIsTyped goes to a file and types a comment there at once: none of
// it is a key, also when the file is still as it was or has no lines.
func TestStackHoldsWhatIsTyped(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*changes.File)
		wait   time.Duration
		typed  string
	}{
		"as it was": {func(f *changes.File) { *f = changed("b.go", "", numbered("b.go line", 6)) }, 50 * time.Millisecond, "sq"},
		"as it is":  {func(f *changes.File) { *f = changed("b.go", "", numbered("b.go line", 6)) }, time.Second, "sq"},
		"no lines":  {func(f *changes.File) { f.Skip = git.Binary }, time.Second, ""},
	} {
		t.Run(name, func(t *testing.T) {
			inStack(t, 124, 40, func(w *world) {
				w.keys("j", "c")
				w.types("mine")
				w.keys("enter", "k")
				files := fives("a.go", "b.go", "c.go")
				c.change(&files[1])
				w.late(files...)
				w.pass(c.wait)
				for _, k := range []string{"f", "enter", "s", "q"} {
					w.take(keyPress(k))
				}
				w.settle()
				w.pass(time.Second)
				if w.quit || w.m.out.busy() || len(w.rex.got()) > 0 || w.m.stack.folded["b.go"] {
					t.Fatalf("a letter was a key: quit %v, sent %d", w.quit, len(w.rex.got()))
				}
				if d, _ := w.m.diff.Writing(); w.m.writing() != (c.typed != "") || d.Text != c.typed {
					t.Fatalf("%q is written, want %q", d.Text, c.typed)
				}
			}, fives("a.go", "b.go", "c.go")...)
		})
	}
}

// TestStackLeavesAFileWithoutLines has the lines go that the cursor is on.
func TestStackLeavesAFileWithoutLines(t *testing.T) {
	inStack(t, 124, 40, func(w *world) {
		w.keys("f", "j")
		files := fives("a.go", "b.go", "c.go")
		files[1].Skip = git.Binary
		w.files(files...)
		w.wantSpot("without lines", "b.go")
		w.keys("j")
		w.wantSpot("down", "c.go")
		w.keys("k", "k")
		w.wantSpot("up", "a.go:5")
	}, fives("a.go", "b.go", "c.go")...)
}

// TestStackComesToTheComment goes to a comment while the files change: the way ends
// there, and nothing goes on to it later.
func TestStackComesToTheComment(t *testing.T) {
	var names []string
	for i := range 14 {
		names = append(names, fmt.Sprintf("f%02d.go", i))
	}
	inStack(t, 124, 14, func(w *world) {
		w.keys("F", "j", "j", "c")
		w.types("far")
		w.keys("enter", "f")
		w.wantSpot("back", "f00.go:1")
		files := fives(names...)
		files[13] = changed("f13.go", "", numbered("f13.go line", 6))
		w.files(files...) // that one is not in sight, and stays as it was
		files = append([]changes.File{}, files...)
		files[0] = changed("f00.go", "", numbered("f00.go line", 6))
		w.late(files...)
		w.wait = 10 * time.Millisecond
		w.keys("C", "enter")
		w.pass(2 * time.Second)
		if c, _ := w.m.diff.Cursor(); c.Comment == "" || w.m.shown.Path != "f13.go" || w.m.trip.stage != 0 {
			t.Fatalf("the way does not end at the comment: %s, %+v", w.spotNow(), w.m.trip)
		}
	}, fives(names...)...)
}

// TestStackBarWhileWriting only scrolls, as with one file.
func TestStackBarWhileWriting(t *testing.T) {
	inStack(t, 124, 20, func(w *world) {
		w.keys("c")
		w.types("mine")
		b := w.scrollbars()[0]
		w.click(b.x, b.top+b.rows-1)
		if !w.m.writing() || w.m.set.Len() != 0 {
			t.Fatal("the comment was closed")
		}
		w.types(" too")
		w.want("mine too")
	}, fives("a.go", "b.go", "c.go", "d.go", "e.go", "f.go")...)
}

// TestGoneBeforeTheComment has the file go in which a comment is about to open: it
// is told, and what is typed for the comment is no key.
func TestGoneBeforeTheComment(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*Options){"one": nil, "stack": stacks} {
		t.Run(name, func(t *testing.T) {
			in(t, 124, 40, change, func(w *world) {
				w.files(fives("a.go", "b.go")...)
				w.m.begin(trip{stage: landing, spot: spot{path: "b.go"}, typed: true})
				w.take(keyPress("s"))
				w.files()
				w.want("b.go has no changes any more")
				w.keys("q")
				if w.quit || w.m.trip.typed || len(w.m.held) > 0 {
					t.Errorf("quit %v, on the way %+v, held %v", w.quit, w.m.trip, w.m.held)
				}
			})
		})
	}
}

// TestStackTypedWhenAFileGoes has the file go in which one types a comment, or is on
// the way to: it is written in the next one, as with one file at a time.
func TestStackTypedWhenAFileGoes(t *testing.T) {
	t.Parallel()
	keys := []string{"enter", "s", "q"}
	for name, do := range map[string]func(w *world, files []changes.File){
		"in it": func(w *world, files []changes.File) {
			w.keys("f")
			w.files(files[0], files[2])
			w.keys(keys...)
		},
		"on the way": func(w *world, files []changes.File) {
			files[1] = changed("b.go", "", numbered("b.go line", 6))
			w.late(files...)
			w.pass(50 * time.Millisecond)
			for _, k := range append([]string{"f"}, keys...) {
				w.take(keyPress(k))
			}
			w.files(files[0], files[2])
		},
	} {
		t.Run(name, func(t *testing.T) {
			inStack(t, 124, 40, func(w *world) {
				w.keys("j", "c")
				w.types("mine")
				w.keys("enter", "k")
				do(w, fives("a.go", "b.go", "c.go"))
				w.pass(2 * time.Second)
				d, _ := w.m.diff.Writing()
				if w.quit || len(w.rex.got()) > 0 || w.m.shown.Path != "c.go" || d.Text != "sq" {
					t.Fatalf("quit %v, sent %d, %q is written in %s", w.quit, len(w.rex.got()), d.Text, w.m.shown.Path)
				}
			}, fives("a.go", "b.go", "c.go")...)
		})
	}
}

// TestStackHoldsForAComment goes from the heading of a folded file, which is still as
// it was, to write on in a comment in it.
func TestStackHoldsForAComment(t *testing.T) {
	inStack(t, 124, 40, func(w *world) {
		w.keys("f", "j", "c")
		w.types("mine")
		w.keys("enter")
		w.m.toggleFile(1)
		w.keys("k")
		files := fives("a.go", "b.go", "c.go")
		files[1] = changed("b.go", "", numbered("b.go line", 6))
		w.files(files...)
		w.wait = 300 * time.Millisecond
		w.keys("j")
		w.wantSpot("before", "b.go")
		for _, k := range []string{"C", "e", "s", "x"} {
			w.take(keyPress(k))
		}
		w.settle()
		w.pass(2 * time.Second)
		if d, _ := w.m.diff.Writing(); len(w.rex.got()) > 0 || !strings.HasPrefix(d.Text, "mine") {
			t.Fatalf("sent %d, %q is written", len(w.rex.got()), d.Text)
		}
	}, fives("a.go", "b.go", "c.go")...)
}

// TestStackLetsGoOfWhatIsFar goes through many files and back: only a few are held at
// a time, nothing gets another height by that, and where one was is still known.
func TestStackLetsGoOfWhatIsFar(t *testing.T) {
	const n = 60
	var files []changes.File
	for i := range n {
		files = append(files, changed(fmt.Sprintf("f%02d.go", i), numbered("line", 40), numbered("line", 40)+"more\n"))
	}
	inStack(t, 124, 20, func(w *world) {
		s := w.m.stack
		most := 0
		for range n - 1 {
			w.keys("f")
			most = max(most, len(w.m.desk.sheets()))
		}
		if s.files[0].on != nil || most > 12 {
			t.Fatalf("%d files are held at one time, the first at the end: %v", most, s.files[0].on != nil)
		}
		if k := len(w.m.places); k > maxPlaces {
			t.Errorf("the places in %d files are kept", k)
		}
		total := s.total()
		for range 20 {
			w.keys("F")
		}
		if s.total() != total {
			t.Errorf("%d rows are %d on the way back", total, s.total())
		}
	}, files...)
}

// TestStackComesBackToWhereItWas has the cursor and an open fold be as they were in a
// file that was let go of.
func TestStackComesBackToWhereItWas(t *testing.T) {
	var files []changes.File
	for i := range 20 {
		files = append(files, changed(fmt.Sprintf("f%02d.go", i), numbered("line", 40), numbered("line", 40)+"more\n"))
	}
	inStack(t, 124, 20, func(w *world) {
		s := w.m.stack
		for !w.m.onHeading() {
			w.keys("k")
		}
		w.keys("j", "enter", "j", "j", "j") // the fold at the start is open
		was, rows := w.spotNow(), s.body(0)
		if rows < 40 {
			t.Fatalf("the fold is not open: %d rows", rows)
		}
		for range 15 {
			w.keys("f")
		}
		if s.files[0].on != nil || s.body(0) != rows {
			t.Fatalf("held: %v, %d rows are %d", s.files[0].on != nil, rows, s.body(0))
		}
		for range 15 {
			w.keys("F")
		}
		w.wantSpot("back", was)
		if s.body(0) != rows {
			t.Errorf("%d rows are %d", rows, s.body(0))
		}
	}, files...)
}

// TestStackJumps goes to changes and comments over the ends of files, also to files
// that were not read.
func TestStackJumps(t *testing.T) {
	var files []changes.File
	for i := range 12 {
		n := fmt.Sprintf("f%02d.go", i)
		// The changes are of the lines 3 and 20.
		was := numbered(n+" line", 40)
		is := strings.Replace(strings.Replace(was, "line 3\n", "third\n", 1), "line 20\n", "twentieth\n", 1)
		files = append(files, changed(n, was, is))
	}
	files[4].Skip = git.Binary
	inStack(t, 124, 20, func(w *world) {
		to := func(key, want string) {
			t.Helper()
			w.keys(key)
			w.wantSpot(key, want)
		}
		w.keys("k", "k", "k", "k")
		to("k", "f00.go")
		to("]", "f00.go:3")
		to("]", "f00.go:20")
		to("]", "f01.go:3")
		to("[", "f00.go:20")
		to("]", "f01.go:3")
		to("]", "f01.go:20")
		to("x", "f01.go")
		to("]", "f02.go:3") // from the heading of a folded one
		to("[", "f00.go:20")
		to("]", "f02.go:3") // what is folded is passed over
		to("]", "f02.go:20")
		to("]", "f03.go:3")
		to("]", "f03.go:20")
		to("]", "f05.go:3") // and what has no lines
		for range 13 {
			w.keys("]")
		}
		w.wantSpot("the last", "f11.go:20")
		to("]", "f11.go:20")
		w.want("no change below")

		w.keys("n")
		w.want("no comment below")
		w.keys("N")
		w.want("no comment above")
		write := func(file, line string) {
			t.Helper()
			for w.m.chosen.Path != file {
				w.keys("F")
			}
			w.toLine(line)
			w.keys("c")
			w.types("on " + line)
			w.keys("enter")
		}
		write("f09.go", "f09.go line 5")
		write("f09.go", "f09.go line 18")
		write("f02.go", "f02.go line 21")
		on := func(key, want string) {
			t.Helper()
			w.keys(key)
			c, _ := w.m.diff.Cursor()
			if i, _ := w.m.set.Get(c.Comment); i.Text != want {
				t.Fatalf("%s: the cursor is on the comment %q in %s, want %q\n%s", key, i.Text, w.spotNow(), want, w.text())
			}
		}
		w.keys("F", "k") // on the way up from the second file
		on("n", "on f02.go line 21")
		w.m.stack.folded["f09.go"] = true // a comment is worth to open it for
		on("n", "on f09.go line 5")
		on("n", "on f09.go line 18")
		w.keys("n")
		w.want("no comment below")
		on("N", "on f09.go line 5")
		on("N", "on f02.go line 21")
		w.keys("N")
		w.want("no comment above")
	}, files...)
}

// TestStackJumpsAtOnce presses the keys faster than files are read.
func TestStackJumpsAtOnce(t *testing.T) {
	var names []string
	for i := range 20 {
		names = append(names, fmt.Sprintf("f%02d.go", i))
	}
	inStack(t, 124, 20, func(w *world) {
		w.wait = 200 * time.Millisecond
		for range 15 {
			w.take(keyPress("]"))
		}
		for range 30 { // one file is read after the other
			w.pass(w.wait)
		}
		w.wantSpot("after all", "f15.go:1")
	}, fives(names...)...)
}

// TestStackJumpStaysInAChoice has a choice of lines not go on in another file.
func TestStackJumpStaysInAChoice(t *testing.T) {
	inStack(t, 124, 40, func(w *world) {
		w.keys("v", "j", "]")
		w.wantSpot("chosen", "a.go:2")
		w.want("no change below")
		w.pass(messageTime)
		w.want("comment on 2 lines")
		w.keys("x")
		w.wantSpot("folded", "a.go")
		w.wantNot("comment on 2 lines")
	}, fives("a.go", "b.go")...)
}

// TestFoldKeysElsewhere tells why there is nothing to fold.
func TestFoldKeysElsewhere(t *testing.T) {
	t.Parallel()
	in(t, 124, 40, nil, func(w *world) {
		w.files(fives("a.go", "b.go")...)
		w.keys("x")
		w.want("only with diff.files = all is there a file to fold")
		w.keys("?")
		w.wantNot("fold all files")
	})
}

func TestFoldKeysInFiles(t *testing.T) {
	inStack(t, 124, 60, func(w *world) {
		w.keys("?")
		w.want("fold all files")
		w.keys("esc", "2", "Z")
		w.want("files are folded only in Changes")
	}, fives("a.go", "b.go")...)
}

// TestStackSearch goes from the search to a line in a folded file.
func TestStackSearch(t *testing.T) {
	inStack(t, 124, 20, func(w *world) {
		w.library()
		w.keys("Z", "/")
		w.types("cart.go:31")
		w.found()
		w.keys("enter")
		w.pass(time.Second)
		w.wantSpot("found", "cart/cart.go:31")
		w.want("▾ cart/cart.go")
		if !w.m.folded["cart/cart_test.go"] {
			t.Error("another file is open")
		}
	}, shop()...)
}

func filesSetting() config.Setting {
	d, _ := config.Find("diff.files")
	return d
}

func filesOf(all bool) string {
	if all {
		return config.FilesAll
	}
	return config.FilesOne
}

// all has the setting be tried as in the popup.
func (w *world) all(on bool) {
	w.t.Helper()
	w.run(w.m.try(filesSetting(), filesOf(on)))
	w.send(nil)
	if (w.m.settings.Diff.Files == config.FilesAll) != on {
		w.t.Fatal("the setting is not in use")
	}
}

// TestFilesSetting turns the setting while one reads and writes: the line, and what
// is written, stay.
func TestFilesSetting(t *testing.T) {
	t.Parallel()
	for _, width := range []int{124, 50} {
		in(t, width, 24, nil, func(w *world) {
			w.files(fives("a.go", "b.go", "c.go")...)
			w.keys("f", "j", "j")
			w.wantSpot("one", "b.go:3")
			w.all(true)
			w.wantSpot("all", "b.go:3")
			w.want("▾ a.go", "▾ b.go", "▾ c.go", "a.go line 5", "c.go line 1")
			w.keys("j")
			w.all(false)
			w.wantSpot("one again", "b.go:4")
			w.wantNot("▾ a.go", "c.go line 1")
			w.want("b.go line 1")

			w.keys("c")
			w.types("half a tho")
			w.all(true)
			w.types("ught")
			w.want("half a thought", "c.go line 1")
			w.all(false)
			w.types("!")
			w.keys("enter")
			if i := w.m.set.List(nil); len(i) != 1 || i[0].Text != "half a thought!" || i[0].Place.Path != "b.go" {
				t.Fatalf("the comments are %+v", i)
			}

			// From the heading of a folded file that was not read.
			w.all(true)
			w.keys("Z", "j")
			w.wantSpot("folded", "c.go")
			w.all(false)
			w.wantSpot("opened", "c.go:1")
			w.want("c.go line 5")
			w.all(true)
			w.want("▸ a.go", "▾ c.go")

			// Below another tab.
			w.keys("2")
			w.all(false)
			w.keys("1")
			w.wantSpot("back in one", "c.go:1")
			w.keys("2")
			w.all(true)
			w.keys("1")
			w.want("▸ a.go", "▾ c.go")
			w.keys("3")
			w.all(false)
			w.keys("1")
			w.want("c.go line 1")
			w.wantNot("▸ a.go")
			w.keys("3")
			w.all(true)
			w.keys("1")
			w.want("▸ a.go", "▾ c.go")

			w.files()
			w.all(false)
			w.want("No uncommitted changes")
			w.all(true)
			w.files(fives("a.go", "d.go")...)
			w.want("▸ a.go", "d.go line 1")
		})
	}
}

// TestFilesSettingWhileRead turns the setting before the file is there.
func TestFilesSettingWhileRead(t *testing.T) {
	t.Parallel()
	in(t, 124, 24, nil, func(w *world) {
		w.files(fives("a.go", "b.go", "c.go")...)
		for i, wait := range []time.Duration{10, 400, 900} {
			w.late(changed("a.go", "", numbered("a.go line", 5)), changed("b.go", "", numbered(fmt.Sprint("b.go is ", i, " line"), 9)), changed("c.go", "", numbered("c", 5)))
			w.wait = time.Second
			w.take(keyPress("f"))
			w.pass(wait * time.Millisecond)
			w.all(i%2 == 0)
			w.pass(5 * time.Second)
			if w.m.shown.Path != w.m.chosen.Path || !w.m.current(w.m.sheet) {
				t.Fatalf("%d: %s is chosen and %s shown", i, w.m.chosen.Path, w.m.shown.Path)
			}
		}
	})
}

// TestFilesSettingToAFoldedFile turns the setting to all on the way into a file that
// was folded the last time all files were shown: the file is opened and read, and
// what was typed for it is no key.
func TestFilesSettingToAFoldedFile(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		keys  []string
		popup bool
		typed string
	}{
		"to a comment, in the popup": {[]string{"C", "enter"}, true, ""},
		"to a file, by the config":   {[]string{"f", "enter", "s", "q"}, false, "minesq"},
	} {
		t.Run(name, func(t *testing.T) {
			in(t, 124, 24, stacks, func(w *world) {
				w.files(fives("a.go", "b.go", "c.go")...)
				w.keys("f", "j", "c")
				w.types("mine")
				w.keys("enter", "x", "F") // b.go is folded
				w.all(false)
				files := fives("a.go", "b.go", "c.go")
				files[1] = changed("b.go", "", numbered("b.go line", 6))
				w.files(files...)
				w.pass(time.Second)
				w.wait = 10 * time.Second // b.go takes its time
				for _, k := range c.keys {
					w.take(keyPress(k))
				}
				if c.popup {
					w.pass(time.Second) // "Loading the file…", and the keys are free
					w.keys(",")
					w.all(true)
					w.keys("esc")
				} else {
					w.all(true)
				}
				for range 30 {
					w.pass(time.Second)
				}
				if w.quit || w.m.waiting() || w.m.trip.stage != nowhere || len(w.m.held) > 0 {
					t.Fatalf("quit %v, waiting %v, on the way %+v, %d keys held", w.quit, w.m.waiting(), w.m.trip, len(w.m.held))
				}
				w.wantSpot("in the file", "b.go:2")
				if d, _ := w.m.diff.Writing(); d.Text != c.typed {
					t.Fatalf("%q is written, want %q", d.Text, c.typed)
				}
			})
		})
	}
}
