package tui

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
)

// long is a file with one change in the middle, so that the rest of it is folded.
var longNew = strings.Replace(numbered("line", 200), "line 100\n", "line 100 is another\n", 1)

// folded is what changed in a repository with a file that did not.
func folded(w *world) {
	w.t.Helper()
	w.tree.files["LICENSE"] = numbered("term", 60)
	w.files(changed("a.go", numbered("line", 200), longNew), shop()[0])
}

// atLine fails unless the cursor is on this line of this file, by its number now.
func (w *world) atLine(path string, line int) {
	w.t.Helper()
	if got := w.m.here(); got != (spot{path, line}) {
		w.t.Fatalf("the cursor is on %+v, want line %d of %s:\n%s", got, line, path, w.text())
	}
	if c, ok := w.m.diff.Cursor(); !ok || w.m.lines.Rows[c.Row].New != line {
		w.t.Fatalf("the cursor is not on line %d itself", line)
	}
}

// goes puts the cursor on a line of the file on the screen.
func (w *world) goes(line int) {
	w.t.Helper()
	w.m.diff.ToLine(line)
	if got := w.m.here().line; got != line {
		w.t.Fatalf("the cursor is on line %d, want %d", got, line)
	}
}

func TestFilesTab(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			folded(w)
			w.keys("2")
			w.want("line 100 is another")
			w.wantNot("unmodified", "@@", "+1 -1")
			golden(t, fmt.Sprintf("files-%d", width), w.text())
			if width == 50 {
				return
			}
			w.want("Files (3)", "LICENSE")
			w.keys("f")
			w.want("term 1")
			w.keys("|") // it stays in one column
			w.want("Files has one version")
			w.keys("1")
			w.want("Changes (2)")
		})
	}
}

// TestSameLine goes to the line in the other tab that one is on in this one.
func TestSameLine(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.want("a.go")
		w.toLine("line 100 is another")
		w.keys("2")
		w.atLine("a.go", 100)
		w.goes(101)
		w.keys("1") // which is among the lines around the change
		w.atLine("a.go", 101)

		// Of a deleted line it is the next one there is.
		w.toLine("line 100")
		w.keys("k")
		if r := w.m.lines.Rows[w.row()]; r.New != 0 {
			w.keys("j")
		}
		w.keys("2")
		w.atLine("a.go", 100)

		// A line that is folded in Changes is unfolded there.
		w.goes(20)
		w.keys("1")
		w.atLine("a.go", 20)
		w.want("line 20 ")
	})
	// And from a fold one gets to the first line in it.
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.keys("pgup", "pgup")
		w.want("enter open")
		first := w.m.here()
		w.keys("2")
		if w.m.here() != first || first.line == 0 {
			t.Errorf("from the fold at %+v one gets to %+v", first, w.m.here())
		}
		w.atLine("a.go", first.line)
	})
	// A file without changes leaves Changes where it was.
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.toLine("line 100 is another")
		w.keys("2", "f")
		w.want("term 1")
		w.keys("1")
		w.want("LICENSE has no changes: Changes stays where it was")
		w.atLine("a.go", 100)
		w.keys("2") // and so does Files keep its own place in other files
		w.atLine("a.go", 100)
	})
}

func (w *world) row() int {
	c, _ := w.m.diff.Cursor()
	return c.Row
}

// TestFilesTabKinds tells what there is instead of lines.
func TestFilesTabKinds(t *testing.T) {
	t.Parallel()
	of := func(f changes.File) changes.Entry { return changes.Entry{File: f} }
	blob := git.Version{Mode: "100644", ID: "now:1", Content: git.Content{Size: 5_000_000, Lines: 70_000}}
	for name, tt := range map[string]struct {
		entry changes.Entry
		err   error
		want  []string
	}{
		"binary":     {entry: of(changes.File{File: git.File{Old: blob, New: blob, Skip: git.Binary}}), want: []string{"Binary file"}},
		"too large":  {entry: of(changes.File{File: git.File{Old: blob, New: blob, Skip: git.TooManyBytes}}), want: []string{"5"}},
		"a link":     {entry: changes.Entry{Kind: git.Link, To: "../else\x1bwhere"}, want: []string{"Symbolic link", `→ "../else\x1bwhere"`}},
		"repository": {entry: changes.Entry{Kind: git.Repository}, want: []string{"A repository of its own"}},
		"a pipe":     {entry: changes.Entry{Kind: git.Special}, want: []string{"Not a regular file"}},
		"gone":       {entry: changes.Entry{Gone: true}, want: []string{"The file is not there any more"}},
		"no right":   {err: errors.New("permission denied"), want: []string{"permission denied"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in(t, 170, 40, nil, func(w *world) {
				w.whole()
				w.disk.set(func() {
					w.disk.files = map[string]string{"b.go": "package b\n"}
					w.disk.kinds = map[string]changes.Entry{"a": tt.entry}
					w.disk.broken = map[string]error{}
					if tt.err != nil {
						w.disk.broken["a"] = tt.err
					}
				})
				w.files()
				w.disk.set(func() { w.disk.files = map[string]string{"b.go": "package b\n"} })
				w.keys("2")
				w.want(append(tt.want, "Files (2)")...)
				if strings.Contains(w.text(), "\x1b") {
					t.Error("what a link says is written as it is")
				}
				w.keys("c")
				w.want("no lines to comment on here")
				if w.m.writing() {
					t.Error("a comment is written on nothing")
				}
				w.keys("esc", "f")
				w.want("package b")
			})
		})
	}
}

// TestFilesTabDeleted has the file on the screen be deleted while it is read,
// and while a comment is written on it.
func TestFilesTabDeleted(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.keys("2")
		w.goes(30)
		w.keys("c")
		w.types("on what is gone")
		w.disk.set(func() { delete(w.disk.files, "a.go") })
		w.tree.mu.Lock()
		delete(w.tree.files, "a.go")
		w.tree.mu.Unlock()
		w.has(changes.Uncommitted{}, reads(shop()[0]))
		w.pass(time.Second)
		w.want("Files (3)", "on what is gone") // nothing moves under the user
		w.keys("enter")
		w.pass(time.Second)
		w.want("Files (2)")
		w.wantNot("on what is gone")
		w.wantKept("on what is gone")
		w.keys("C")
		w.want("on what is gone", "stale")
	})
}

// TestFilesTabChanges reads the file again when it was written, and stays at the
// line one is at.
func TestFilesTabChanges(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.keys("2")
		w.goes(60)
		w.keys("c")
		w.types("here")
		w.keys("enter")
		w.disk.set(func() { w.disk.files["a.go"] = "// one more\n" + longNew })
		w.settle()
		w.want("1 comment followed its code", "here")
		w.atLine("a.go", 61)
		// Another file is no reason to draw this one anew.
		at := w.m.diff.Place()
		lines := w.m.lines
		w.disk.set(func() { w.disk.files["made.go"] = "package made\n" })
		w.settle()
		w.want("Files (4)")
		if w.m.lines != lines || !reflect.DeepEqual(w.m.diff.Place(), at) {
			t.Error("the file on the screen was shown anew")
		}
	})
}

// TestFilesTabReadWhileWriting has the answer of a read come when a comment was
// begun after it was asked for. The lines stay as they are until that is over.
func TestFilesTabReadWhileWriting(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.keys("2")
		w.goes(60)
		w.wait = 100 * time.Millisecond
		w.disk.set(func() { w.disk.files["a.go"] = "// one more\n" + longNew })
		w.pass(150 * time.Millisecond)
		if !w.m.all.reading {
			t.Fatal("the file is not being read")
		}
		w.keys("c")
		w.types("half")
		lines := w.m.lines
		w.pass(time.Second)
		if !w.m.writing() || w.m.lines != lines {
			t.Fatal("the lines went away under the comment")
		}
		w.keys("enter")
		for range 5 {
			w.pass(200 * time.Millisecond)
		}
		w.atLine("a.go", 61)
		if i := w.m.set.List(nil)[0]; i.Text != "half" || i.Place.New.Start != 61 {
			t.Errorf("the comment is %+v", i)
		}
	})
}

// TestFilesTabFails keeps the list when it cannot be read again.
func TestFilesTabFails(t *testing.T) {
	t.Parallel()
	in(t, 124, 20, nil, func(w *world) {
		folded(w)
		w.disk.set(func() { w.disk.fail = errors.New("git ls-files: no luck") })
		w.keys("2")
		w.want("Could not list the files", "git ls-files: no luck", "r try again")
		w.disk.set(func() { w.disk.fail = nil })
		w.keys("r")
		w.want("Files (3)", "a.go")
		w.disk.set(func() { w.disk.fail = errors.New("git ls-files: no luck") })
		w.settle()
		w.want("refresh failed: git ls-files: no luck", "Files (3)")
		w.pass(messageTime)
		w.want("not up to date")
	})
	in(t, 124, 20, nil, func(w *world) {
		w.files()
		w.keys("2")
		w.want("No files", "Files (0)")
	})
	in(t, 124, 20, nil, func(w *world) {
		folded(w)
		w.wait = time.Second
		w.take(keyPress("2"))
		w.pass(patience)
		w.want("Loading files…")
		w.keys("1") // which does not wait
		w.want("Changes (2)")
	})
}

// TestTabsShareComments shows a comment on a line that is there now in both tabs,
// one on a file without changes in Files alone, and one on deleted lines in the
// view it was written in alone.
func TestTabsShareComments(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.writes("line 100 is another", "from the changes")
		w.keys("2")
		w.want("from the changes")
		w.goes(30) // folded in Changes
		w.keys("c")
		w.types("from the file")
		w.keys("enter", "f", "c")
		w.types("on the license")
		w.keys("enter", "1")
		w.pass(messageTime)
		w.want("● 3 unsent comments")
		w.wantNot("on the license")
		w.keys("N", "N", "N")
		w.want("from the file") // its fold is open
		w.keys("C")
		w.want("in Files", "on the license")
		w.onto("on the license")
		w.keys("enter")
		w.want("went to Files", "term 1", "on the license")

		w.keys("1")
		w.toLine("line 100")
		if r := w.m.lines.Rows[w.row()]; r.New != 0 {
			w.keys("k")
		}
		if r := w.m.lines.Rows[w.row()]; r.New != 0 {
			t.Fatalf("the cursor is on %+v", r)
		}
		w.keys("c")
		w.types("on what was there")
		w.keys("enter", "2")
		w.pass(messageTime)
		w.want("● 4 unsent comments")
		w.wantNot("on what was there")
		w.keys("C")
		w.want("in uncommitted ·")
		w.onto("on what was there")
		w.keys("enter")
		w.want("went to uncommitted", "on what was there", "Changes (2)")
	})
}

// onto moves in the list of comments to the one that says s.
func (w *world) onto(s string) {
	w.t.Helper()
	for range 10 {
		w.keys("k")
	}
	for range 10 {
		if w.onItem(s) {
			return
		}
		w.keys("j")
	}
	w.t.Fatalf("no %q in the list:\n%s", s, w.text())
}

// TestCommentStaleInFile tells that the lines of a comment are gone, in Files
// and for a comment that was written in Changes.
func TestCommentStaleInFile(t *testing.T) {
	t.Parallel()
	for name, write := range map[string]func(w *world){
		"written in files": func(w *world) {
			w.keys("2")
			w.goes(100)
			w.keys("c")
			w.types("about this")
			w.keys("enter")
		},
		"written in changes": func(w *world) {
			w.writes("line 100 is another", "about this")
			w.keys("2")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in(t, 170, 40, nil, func(w *world) {
				folded(w)
				write(w)
				w.want("about this")
				rewritten := strings.Replace(longNew, "line 100 is another\n", "nothing alike\n", 1)
				w.has(changes.Uncommitted{}, reads(changed("a.go", numbered("line", 200), rewritten)))
				w.disk.set(func() { w.disk.files["a.go"] = rewritten })
				w.settle()
				w.want("1 comment is stale: its lines were rewritten", "stale")
				if i := w.m.set.List(nil)[0]; !i.Place.Stale {
					t.Errorf("it is at %+v", i.Place)
				}
				// Its lines are back.
				w.has(changes.Uncommitted{}, reads(changed("a.go", numbered("line", 200), longNew)))
				w.disk.set(func() { w.disk.files["a.go"] = longNew })
				w.settle()
				if i := w.m.set.List(nil)[0]; i.Place.Stale {
					t.Errorf("it is still at %+v", i.Place)
				}
			})
		})
	}
}

// TestCommentStaleInFileFromChanges has the file change while the other tab is on
// the screen: the comment is where its lines are as soon as one is back.
func TestCommentStaleInFileFromChanges(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.keys("2")
		w.goes(100)
		w.keys("c")
		w.types("about this")
		w.keys("enter", "1")
		w.want("about this")
		moved := changed("a.go", numbered("line", 200), "// one more\n"+longNew)
		w.files(moved, shop()[0])
		w.want("1 comment followed its code")
		w.keys("2")
		w.want("about this")
		if i := w.m.set.List(nil)[0]; i.Place.Stale || i.Place.New.Start != 101 {
			t.Errorf("it is at %+v", i.Place)
		}
		if n := len(w.m.boxes(w.m.sheet)); n != 1 {
			t.Errorf("%d comments are on the screen", n)
		}
	})
}

// TestScopeBesideFiles changes the scope in the header without leaving Files.
func TestScopeBesideFiles(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.keys("2")
		w.want("Files (")
		at := w.m.here()
		w.keys("shift+tab")
		w.inScope(changes.Branch{Base: "main"})
		w.want("Files (")
		if w.m.here() != at {
			t.Errorf("the cursor went from %+v to %+v", at, w.m.here())
		}
		w.keys("1")
		w.want("Changes (", "vs main")
	})
}

// TestTabWhileWriting keeps what was typed when a tab is pressed.
func TestTabWhileWriting(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.toLine("line 100 is another")
		w.keys("c")
		w.types("12") // which are the keys of the tabs
		w.clickOn("Files")
		w.want("Files (3)", "12")
		w.wantKept("12")
		w.clickOn("Changes")
		w.want("Changes (2)", "12")
	})
}

// TestScopeWhileWritingLow keeps what was typed when a scope is pressed on a
// screen of one row, where the header is in the place of the keys.
func TestScopeWhileWritingLow(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.keys("c")
		w.types("kept")
		w.send(tea.WindowSizeMsg{Width: 170, Height: 1})
		w.clickOn("last turn")
		if w.m.writing() || w.m.set.Len() != 1 {
			t.Errorf("writing %v, and %d comments are kept", w.m.writing(), w.m.set.Len())
		}
	})
}

// TestTabKeysWait goes to the other tab and does there what was pressed after.
func TestTabKeysWait(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.wait = 50 * time.Millisecond
		for _, k := range []string{"2", "f", "c", "o", "k"} {
			w.take(keyPress(k))
		}
		w.pass(time.Second)
		w.pass(time.Second)
		w.pass(time.Second)
		w.keys("enter")
		w.pass(time.Second)
		if l := w.m.set.List(nil); len(l) != 1 || l[0].Code.Path != "LICENSE" || l[0].Text != "ok" {
			t.Errorf("the comments are %+v:\n%s", l, w.text())
		}
	})
}

// TestPlacesOfFiles keeps the place in the files one was in last, and not in all
// there are: each place holds on to the text of its file.
func TestPlacesOfFiles(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		for i := range maxPlaces + 10 {
			w.tree.files[fmt.Sprintf("n%02d.txt", i)] = numbered("line", 100)
		}
		w.files()
		w.keys("2")
		for range maxPlaces + 9 {
			w.goes(70)
			w.keys("f")
		}
		if n := len(w.m.places); n == 0 || n > maxPlaces {
			t.Errorf("%d places are kept", n)
		}
		w.keys("F")
		if at := w.m.here(); at.line != 70 {
			t.Errorf("back in the file before the cursor is at %+v", at)
		}
	})
}

// used is how much of the processors the tests have taken so far.
func used(t *testing.T) time.Duration {
	t.Helper()
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
		t.Fatal(err)
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// TestManyFiles lists 100,000 files, moves among them and folds them. The time is
// not tight: it is for what would take seconds at every key. It is that of the
// processors, as the time on the clock depends on what else the computer does,
// and no test runs beside this one, whose time would count too.
func TestManyFiles(t *testing.T) {
	start := used(t)
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		all := make(map[string]string, 100_000)
		for i := range 100_000 {
			all[fmt.Sprintf("dir%03d/sub%02d/file%06d.go", i/1000, i/50%20, i)] = "package x\n"
		}
		w.disk.set(func() { w.disk.files = all })
		w.keys("2")
		w.want("Files (100,000)", "dir000/")
		for range 200 {
			w.keys("f")
		}
		w.keys("tab")
		for range 200 {
			w.keys("pgdown", "j")
		}
		w.keys("h", "h", "l", "enter")
		w.disk.set(func() { w.disk.files["dir000/a.go"] = "package a\n" })
		w.settle()
		w.want("Files (100,001)")
	})
	if took := used(t) - start; took > 30*time.Second {
		t.Errorf("it took %v", took)
	}
}

// TestLookOlderThanTheFile has a look at the comments of other files end after
// the user went to one of these, which was read later than the look began. The
// lines on the screen are not those that the look saw.
func TestLookOlderThanTheFile(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.keys("2")
		w.goes(60)
		w.keys("c")
		w.types("here")
		w.keys("enter")
		w.settle()
		before := w.m.set.List(nil)
		places, err := comment.Follow(t.Context(), before, comment.Now{View: comment.View{Scope: comment.Files},
			Files: []comment.File{{Path: "a.go", Old: comment.Text(longNew), New: comment.Text(longNew)}}})
		if err != nil {
			t.Fatal(err)
		}
		w.disk.set(func() { w.disk.files["a.go"] = "// one more\n" + longNew })
		w.settle()
		at := w.m.set.List(nil)[0].Place
		if at == before[0].Place {
			t.Fatal("the comment did not follow its line")
		}
		before[0].Place.Path = "elsewhere.go" // where it was when the look began
		w.take(lookedMsg{view: w.m.seen(), revision: w.m.revision, items: before, places: places})
		if got := w.m.set.List(nil)[0].Place; got != at {
			t.Errorf("the comment is at %+v, and its line at %+v", got, at)
		}
	})
}

// TestIgnoredFiles opens and closes ignored folders in the Files tab.
func TestIgnoredFiles(t *testing.T) {
	t.Parallel()
	ignored := func(w *world) {
		folded(w)
		w.disk.set(func() {
			w.disk.ignored = []string{"node_modules/", "x.log"}
			w.disk.in = map[string]git.Inside{
				"node_modules/":     {Paths: []string{"node_modules/b.js", "node_modules/own/"}},
				"node_modules/own/": {Paths: []string{"node_modules/own/c.js"}, More: true},
			}
			w.disk.files["x.log"], w.disk.files["node_modules/b.js"], w.disk.files["node_modules/own/c.js"] = "logged\n", "let b\n", "let c\n"
		})
		w.disk.hide = func(p string) bool { return p == "x.log" || strings.HasPrefix(p, "node_modules/") }
		w.keys("2")
	}
	in(t, 170, 40, nil, func(w *world) {
		ignored(w)
		w.want("Files (3)", "▸ node_modules/", "x.log")
		w.wantNot("b.js")
		w.clickOn("▸ node_modules/")
		w.want("Files (3)", "▾ node_modules/", "b.js", "▸ node_modules/own/")
		w.clickOn("▸ node_modules/own/")
		w.want("▾ node_modules/own/", "c.js", "only 1 of what is in node_modules/own/ are listed")
		w.clickOn("c.js")
		w.want("let c")
		// What is in them is read again along with the rest.
		w.disk.set(func() {
			w.disk.in["node_modules/"] = git.Inside{Paths: []string{"node_modules/made.js", "node_modules/own/"}}
		})
		w.settle()
		w.want("made.js", "let c")
		w.wantNot("b.js")
		w.disk.set(func() { delete(w.disk.in, "node_modules/own/") })
		w.settle()
		w.want("▸ node_modules/own/")
		w.wantNot("c.js  ")
		w.clickOn("▾ node_modules/")
		w.want("▸ node_modules/")
		w.wantNot("made.js", "▸ node_modules/own/")
		w.disk.set(func() { delete(w.disk.in, "node_modules/") })
		w.clickOn("▸ node_modules/")
		w.want("cannot open node_modules/", "▸ node_modules/")
	})
	in(t, 50, 40, nil, func(w *world) {
		ignored(w)
		w.keys("z")
		w.want("▸ node_modules/")
		w.clickOn("▸ node_modules/")
		w.clickOn("▸ node_modules/")
		w.want("▾ node_modules/", "b.js")
	})
}

// TestOpenedDuringAListing opens a folder while the files are listed, which are
// others then.
func TestOpenedDuringAListing(t *testing.T) {
	t.Parallel()
	for _, wait := range []time.Duration{0, 50 * time.Millisecond, 100 * time.Millisecond, 150 * time.Millisecond} {
		in(t, 170, 40, nil, func(w *world) {
			folded(w)
			w.disk.set(func() {
				w.disk.ignored = []string{"build/"}
				w.disk.in = map[string]git.Inside{"build/": {Paths: []string{"build/out.js"}}}
			})
			w.keys("2")
			w.disk.set(func() {
				w.disk.files["made.go"], w.disk.wait = "package made\n", func() time.Duration { return 100 * time.Millisecond }
			})
			w.pass(wait)
			w.clickOn("▸ build/")
			for range 20 {
				w.pass(50 * time.Millisecond)
			}
			w.want("▾ build/", "out.js", "made.go", "Files (4)")
		})
	}
}

// TestCommentInClosedFolder goes from the list of comments to one in an ignored
// folder that was closed since, with another folder on the way.
func TestCommentInClosedFolder(t *testing.T) {
	t.Parallel()
	ready := func(w *world) {
		w.t.Helper()
		folded(w)
		w.disk.hide = func(p string) bool { return strings.HasPrefix(p, "build/") }
		w.disk.set(func() {
			w.disk.ignored = []string{"build/"}
			w.disk.in = map[string]git.Inside{
				"build/":      {Paths: []string{"build/deep/"}},
				"build/deep/": {Paths: []string{"build/deep/out.js"}},
			}
			w.disk.files["build/deep/out.js"] = "let a\nlet b\n"
		})
		w.tree.files["build/deep/out.js"] = "let a\nlet b\n"
		w.keys("2")
		w.clickOn("▸ build/")
		w.clickOn("▸ build/deep/")
		w.clickOn("out.js")
		w.keys("enter") // to its lines
		w.writes("let b", "why this one")
		w.clickOn("▾ build/")
		w.want("▸ build/")
		w.wantNot("out.js")
	}
	there := func(w *world) {
		w.t.Helper()
		for range 5 {
			w.pass(100 * time.Millisecond)
		}
		w.want("▾ build/deep/", "out.js", "let b", "why this one", "went to Files")
		w.wantNot("not there", "cannot be shown")
		w.atLine("build/deep/out.js", 2)
	}
	in(t, 170, 40, nil, func(w *world) {
		ready(w)
		w.keys("C")
		w.want("why this one")
		w.wantNot("not among the changes")
		w.keys("enter")
		there(w)
	})
	in(t, 170, 40, nil, func(w *world) { // from the other tab, with a slow disk
		ready(w)
		w.keys("1", "C")
		w.disk.set(func() { w.disk.wait = func() time.Duration { return 50 * time.Millisecond } })
		w.keys("enter")
		there(w)
	})
	in(t, 170, 40, nil, func(w *world) { // there is more in the folder than is listed
		ready(w)
		w.disk.set(func() {
			w.disk.in["build/"] = git.Inside{More: true, Paths: []string{"build/a.js"}}
			w.disk.in["build/deep/"] = git.Inside{More: true, Paths: []string{"build/deep/a.js"}}
		})
		w.keys("C", "enter")
		there(w)
		w.disk.set(func() { w.disk.files["made.go"] = "package made\n" })
		w.settle()
		there(w)
	})
	in(t, 170, 40, nil, func(w *world) {
		ready(w)
		w.disk.set(func() { delete(w.disk.in, "build/deep/") })
		w.keys("C", "enter")
		w.want("cannot open build/deep/", "▸ build/")
		w.keys("f") // and one can go on
		w.wantNot("why this one")
	})
}

// TestLateClosedFolder goes to a comment in a folder that cannot be opened, and to
// another comment before that is known. The first is told of, and the second is
// gone to.
func TestLateClosedFolder(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.disk.hide = func(p string) bool { return strings.HasPrefix(p, "build/") }
		w.disk.set(func() {
			w.disk.ignored = []string{"build/"}
			w.disk.in = map[string]git.Inside{"build/": {Paths: []string{"build/out.js"}}}
			w.disk.files["build/out.js"] = "let a\nlet b\n"
		})
		w.tree.files["build/out.js"] = "let a\nlet b\n"
		w.keys("shift+tab")
		w.pickCommit()
		w.writes("in one commit", "on a commit")
		w.keys("shift+tab", "2")
		w.clickOn("▸ build/")
		w.clickOn("out.js")
		w.keys("enter")
		w.writes("let b", "in a folder")
		w.clickOn("▾ build/")

		w.disk.set(func() {
			delete(w.disk.in, "build/")
			w.disk.wait = func() time.Duration { return 200 * time.Millisecond }
		})
		w.toItem("in a folder")
		w.take(keyPress("enter"))
		w.take(keyPress("C"))
		for !w.onItem("on a commit") {
			w.take(keyPress("k"))
		}
		w.read.mu.Lock()
		w.read.first = nil
		w.read.mu.Unlock()
		w.take(keyPress("enter"))
		w.pass(time.Second)
		w.want("cannot open build/")
		w.read.answers <- changes.Update{Scope: oneCommit, Changed: true, State: &changes.State{
			Files: []changes.File{changed("cart/cart.go", oldCart, oldCart+"// in one commit\n")}}}
		w.settle()
		if c, _ := w.m.diff.Cursor(); w.m.tab != changesTab || c.Comment == "" {
			t.Errorf("the cursor is not on the comment that was asked for last:\n%s", w.text())
		}
	})
}

// TestPRWhileFilesLooks opens the PR tab while Files is still on its way to the
// line one was on. It goes on below.
func TestPRWhileFilesLooks(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.whole(shop()...)
		w.openPR(shopPR())
		w.keys("2", "1")
		w.files(changed("made.go", "", "package made\n\nvar a, b int\n"))
		w.toLine("var a, b")
		w.tree.files["made.go"] = "package made\n\nvar a, b int\n"
		w.disk.mu.Lock() // which is not told, so that the list is older than the file
		w.disk.files["made.go"] = "package made\n\nvar a, b int\n"
		w.disk.wait = func() time.Duration { return 200 * time.Millisecond }
		w.disk.mu.Unlock()
		w.take(keyPress("2"))
		w.take(keyPress("3"))
		for range 10 {
			w.pass(100 * time.Millisecond)
		}
		if !w.m.pr.open {
			t.Fatal("the PR tab is left")
		}
		w.keys("2")
		w.atLine("made.go", 3)
	})
}

// TestBackBeforeTheNextFile leaves Changes while the next file is still being
// opened, and comes back to the one that is on the screen. The other is not
// waited for: every key would be held for good.
func TestBackBeforeTheNextFile(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.whole(shop()...)
		w.keys("1")
		w.files(shop()...)
		first := w.m.shown.Path
		w.wait = time.Second
		quiet := func() { // one answer is asked for after another
			for range 10 {
				w.pass(time.Second)
			}
		}
		w.keys("f")
		if w.m.chosen.Path == first || w.m.shown.Path != first {
			t.Fatalf("%s is chosen and %s shown", w.m.chosen.Path, w.m.shown.Path)
		}
		w.keys("2")
		quiet()
		if w.m.shown.Path != first {
			t.Fatalf("%s is shown in Files, of %v:\n%s", w.m.shown.Path, w.m.tab, w.text())
		}
		w.keys("1")
		quiet()
		if w.m.chosen != w.m.shown || w.m.waiting() {
			t.Errorf("%s is chosen and %s shown", w.m.chosen.Path, w.m.shown.Path)
		}
		w.keys("c")
		if !w.m.writing() {
			t.Error("no comment can be written")
		}
	})
}

// TestGoneBeforeTheNextFile leaves Changes while the file on the screen is gone
// from them and the next one is still being opened. Its place is not kept.
func TestGoneBeforeTheNextFile(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(changed("a.go", "a\n", "b\n"), changed("b.go", "a\n", "b\n"))
		w.wait = time.Second
		w.files(changed("b.go", "a\n", "c\n"))
		if w.m.chosen.Path != "b.go" || w.m.shown.Path != "a.go" {
			t.Fatalf("%s is chosen and %s shown", w.m.chosen.Path, w.m.shown.Path)
		}
		w.keys("2")
		w.m.onChanges(func() {
			if _, kept := w.m.places["a.go"]; kept {
				t.Error("the place of a file that is gone is kept")
			}
		})
	})
}

// TestThereAndBackBeforeFollowed writes on a line in Files that is another one in
// the changes as they were read, and goes to them twice, faster than comments are
// followed. The comment is not shown until its line is known.
func TestThereAndBackBeforeFollowed(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		was := "first\n" + numbered("line", 20)
		w.files(changed("a.go", was, was+"last\n"))
		w.whole(changed("a.go", was, "one more\nand another\n"+was+"last\n"))
		w.keys("2")
		w.writes("line 5", "mine")
		w.take(keyPress("1")) // and away again before an answer comes
		w.keys("2")
		w.take(keyPress("1"))
		if n := len(w.m.boxes(w.m.sheet)); w.m.tab != changesTab || w.m.shown.Path != "a.go" || n != 0 {
			t.Errorf("%d comments are shown on %q, and where they are is not known", n, w.m.shown.Path)
		}
		w.settle()
		if n := len(w.m.boxes(w.m.sheet)); n != 1 {
			t.Errorf("%d comments are shown", n)
		}
		w.want("mine")
	})
}
