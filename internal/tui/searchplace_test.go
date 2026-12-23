package tui

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/git"
)

// searchable has the search know of the files there are.
func (w *world) searchable() {
	w.disk.mu.Lock()
	defer w.disk.mu.Unlock()
	maps.Copy(w.tree.files, w.disk.files)
}

// finds searches the code for words and goes to the first line with them.
func (w *world) finds(words string) {
	w.t.Helper()
	w.search(words)
	w.keys("enter")
}

func (w *world) search(words string) {
	w.t.Helper()
	w.keys("/")
	p, ok := w.m.over.(*searchPopup)
	if !ok {
		w.t.Fatalf("the search does not open:\n%s", w.text())
	}
	if !p.code {
		w.keys("tab")
	}
	w.keys("ctrl+u")
	w.types(words)
	w.found()
}

// TestSearchOpensInFiles opens there what Changes does not have, stays in the
// tab one is in, and leaves the other tab as it was.
func TestSearchOpensInFiles(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			folded(w)
			w.searchable()
			w.toLine("line 100 is another")
			w.finds("term 47")
			w.want("opened in Files: it has no changes")
			w.atLine("LICENSE", 47)
			golden(t, fmt.Sprintf("search-in-files-%d", width), w.text())
			w.keys("1")
			w.atLine("a.go", 100)

			// In Files it is there that a changed file opens too, and what was
			// closed without going anywhere moved nothing.
			w.keys("2")
			w.finds("line 150")
			w.atLine("a.go", 150)
			w.search("term 3")
			w.keys("esc")
			w.atLine("a.go", 150)
			if w.m.tab != filesTab {
				t.Error("it went to the other tab")
			}
			w.keys("1")
			w.atLine("a.go", 150)
			w.finds("line 20") // folded there, and in the tab all the same
			w.atLine("a.go", 20)
			if w.m.tab != changesTab {
				t.Error("a file that changed opened in Files")
			}
		})
	}
}

// TestSearchInCommits does not take the lines a file has now for those of a
// commit.
func TestSearchInCommits(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.pickCommit()
		path := w.m.shown.Path
		w.tree.files[path], w.tree.files["other"] = "one\ntwo\n", "three\nfour\n"
		w.whole()
		w.finds("two")
		w.want("opened in Files: the lines of commits can be others")
		w.atLine(path, 2)
		w.keys("1")
		w.inScope(oneCommit)
		w.finds("four")
		w.want("opened in Files: it has no changes")
		w.atLine("other", 2)
	})
}

// TestSearchGone tells of a file that is not there when one goes to it, and
// looks for one that is newer than the list of Files.
func TestSearchGone(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.searchable()
		w.keys("2")
		w.atLine("a.go", w.m.here().line)
		at := w.m.here()

		// The search knows of files that the list does not have.
		w.tree.files["gone"] = "was here\n"
		w.finds("was here")
		w.want("gone is not there any more: Files stays where it was")
		w.atLine(at.path, at.line)

		w.disk.set(func() { w.disk.left = 5 })
		w.settle()
		w.finds("was here")
		w.want("gone is not among the 3 files listed: Files stays where it was")
		w.atLine(at.path, at.line)

		w.disk.mu.Lock() // it is written, and nobody was told yet
		w.disk.left = 0
		w.disk.files["gone"] = "x\nwas here\nend\n"
		w.disk.mu.Unlock()
		w.tree.files["gone"] = "x\nwas here\nend\n"
		w.wait = patience / 5 // later the keys would not wait for the file
		w.search("was here")
		w.pass(time.Second)
		w.keys("enter", "j") // the key waits for the place
		for range 5 {        // the listing and the file take their time one after the other
			w.pass(100 * time.Millisecond)
		}
		w.wantNot("is not")
		w.atLine("gone", 3)
	})
	// With an ignored folder open its content is read again before the list is
	// there, and the place waits for that as well.
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.searchable()
		w.disk.set(func() {
			w.disk.ignored = []string{"zz/"}
			w.disk.in = map[string]git.Inside{"zz/": {Paths: []string{"zz/a.js"}}}
		})
		w.keys("2")
		w.clickOn("▸ zz/")
		w.want("a.js")
		w.disk.mu.Lock()
		w.disk.files["gone"] = "x\nwas here\n"
		w.disk.mu.Unlock()
		w.tree.files["gone"] = "x\nwas here\n"
		w.finds("was here")
		w.wantNot("is not")
		w.atLine("gone", 2)
	})
	// The file on the screen goes away with the list made for the place, which
	// is nothing the user did.
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.searchable()
		w.disk.set(func() {
			w.disk.ignored = []string{"zz/"}
			w.disk.in = map[string]git.Inside{"zz/": {Paths: []string{"zz/a.js"}}}
			w.disk.files["zz/a.js"] = "let a\n"
		})
		w.disk.hide = func(p string) bool { return strings.HasPrefix(p, "zz/") }
		w.keys("2")
		w.clickOn("▸ zz/")
		w.clickOn("a.js")
		w.want("let a")
		w.disk.mu.Lock()
		w.disk.files["gone"] = "x\nwas here\n"
		w.disk.in["zz/"] = git.Inside{}
		w.disk.mu.Unlock()
		w.tree.files["gone"] = "x\nwas here\n"
		w.finds("was here")
		w.atLine("gone", 2)
	})
	// It goes away between the search and the reading.
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.searchable()
		w.keys("2", "1")
		w.search("term 47")
		w.disk.mu.Lock()
		delete(w.disk.files, "LICENSE")
		w.disk.mu.Unlock()
		w.keys("enter")
		w.want("The file is not there any more")
		w.keys("e") // and rexiew goes on
	})
}

// TestSoughtIsLeft does not go to a place that one did not wait for.
func TestSoughtIsLeft(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.searchable()
		w.keys("2")
		w.tree.files["new"] = "needle\n"
		w.search("needle")
		w.wait = time.Second
		w.disk.mu.Lock()
		w.disk.files["new"] = "needle\n"
		w.disk.mu.Unlock()
		w.keys("enter")
		w.clickOn("LICENSE")
		for range 5 {
			w.pass(time.Second)
		}
		if w.m.shown.Path != "LICENSE" || len(w.m.held) > 0 {
			t.Errorf("%q is shown, and not the file that was clicked", w.m.shown.Path)
		}
	})
}

// TestPlaceStays has everything arrive that can after one went to a line, and
// the cursor be where it is.
func TestPlaceStays(t *testing.T) {
	t.Parallel()
	for _, words := range []string{"term 47", "line 20"} {
		in(t, 170, 40, nil, func(w *world) {
			folded(w)
			w.searchable()
			w.finds(words)
			at := w.m.here()
			w.keys("r")
			w.pass(time.Second)
			w.atLine(at.path, at.line)
			w.turn("begun", true)
			w.pass(time.Second)
			w.atLine(at.path, at.line)
			w.disk.Refresh()
			w.files(changed("a.go", numbered("line", 200), longNew), shop()[0])
			w.pass(time.Second)
			w.atLine(at.path, at.line)
			w.keys("j", "j")
			w.files(changed("a.go", numbered("line", 200), longNew+"more\n"))
			w.pass(time.Second)
			w.atLine(at.path, at.line+2)
		})
	}
	// The changes come between enter and the lines of the file.
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.searchable()
		w.keys("f")
		w.search("line 150")
		w.wait = time.Second
		w.keys("enter")
		w.files(changed("a.go", numbered("line", 200), "first\n"+longNew), shop()[0])
		w.pass(5 * time.Second)
		w.atLine("a.go", 151) // which is "line 150" now
	})
}

// TestToolsInFiles has the bar and the editor work in the other tab too, also on
// rendered Markdown.
func TestToolsInFiles(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		folded(w)
		w.searchable()
		w.tree.files["guide.md"] = "# Guide\n\nFirst words.\n\n" + strings.Repeat("More of them.\n\n", 40) + "The needle is here.\n"
		w.files(changed("a.go", numbered("line", 200), longNew), shop()[0])
		w.finds("term 47")
		w.keys("ctrl+f")
		w.want("find  term 47", "1/1")
		w.types("term 5")
		w.want("/11")
		w.keys("enter", "esc", ":")
		w.want("1-60")
		w.types("12")
		w.keys("enter", "e")
		w.atLine("LICENSE", 12)
		w.want("opened LICENSE:12")
		w.keys(":")
		w.clickOn("Changes")
		w.wantNot("line  a number")

		w.finds("needle is")
		w.want("opened in Files")
		if at := w.m.here(); at != (spot{"guide.md", 85}) {
			t.Errorf("the cursor is on %+v", at)
		}
		w.rendered("guide.md", w.m.diff.Rendered())
		if !w.m.diff.Rendered() {
			w.keys("m")
		}
		w.keys("ctrl+f")
		w.want("find  needle is", "1/1")
		w.types("first")
		w.keys("esc", "e")
		w.want("opened guide.md:3")
		w.keys(":", "8", "5", "enter")
		if at := w.m.here(); at != (spot{"guide.md", 85}) {
			t.Errorf("the line is %+v", at)
		}
	})
}

// TestSearchEndedEarly never lets one think that all was searched.
func TestSearchEndedEarly(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			w.library()
			w.files(shop()...)
			w.finder().ends = git.RanOutOfTime
			w.search("Rate")
			w.want("code 2+", "ended after 2 s: there can be more")
			golden(t, fmt.Sprintf("search-early-%d", width), w.text())
			w.keys("ctrl+u")
			w.types("package")
			w.found()
			w.want("ended after 2 s: there can be more")

			w.finder().ends = git.CouldNotReadAll
			w.keys("ctrl+u")
			w.types("Rate")
			w.found()
			w.want("code 2+", "some files could not be read")
			w.finder().ends, w.finder().fails = git.SearchedAll, errors.New("no luck")
			w.keys("ctrl+u")
			w.types("Cart")
			w.found()
			w.want("code 2+", "the search failed: no luck")
			w.finder().ends, w.finder().fails = git.CouldNotReadAll, nil
			w.keys("ctrl+u")
			w.types("nowhere")
			w.found()
			w.want("none found, but some files could not be read")
			w.wantNot("no matches")

			w.finder().left = 7
			w.keys("esc", "/", "tab")
			w.found()
			w.want("no match among the first 9 files")
		})
	}
	// Nothing is said to be missing while the search goes on.
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.files(shop()...)
		w.finder().takes(time.Second, 0)
		w.search("nowhere")
		for range 8 {
			w.pass(time.Second)
			w.want("searching…")
			w.wantNot("no matches")
		}
		w.pass(3 * time.Second)
		w.want("no matches in the files as they are now")
	})
}

// TestSearchFromFiles lists the files that changed first there too.
func TestSearchFromFiles(t *testing.T) {
	in(t, 170, 40, nil, func(w *world) {
		w.library()
		w.files(shop()...)
		w.keys("2", "/")
		w.found()
		p, ok := w.m.over.(*searchPopup)
		if !ok || len(p.files) == 0 {
			t.Fatal("nothing is listed")
		}
		for i, f := range p.files {
			_, changed := w.m.byPath[f.path]
			if want := i < len(w.m.byPath); changed != want {
				t.Errorf("%q is number %d", f.path, i)
			}
		}
	})
}

// TestSearchWithoutChanges says of no file that it has no changes when they
// could not be read, or are too many to know.
func TestSearchWithoutChanges(t *testing.T) {
	t.Parallel()
	for _, u := range []changes.Update{{Err: errors.New("no luck")}, {State: &changes.State{TooMany: 30_000}}} {
		in(t, 170, 40, nil, func(w *world) {
			u.Scope = w.read.at()
			w.read.answers <- u
			w.tree.files["x"] = "needle\n"
			w.whole()
			w.settle()
			w.finds("needle")
			w.want("opened in Files: its changes are not known")
			w.atLine("x", 1)
		})
	}
}
