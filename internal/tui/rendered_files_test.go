package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/git"
)

// guide is a Markdown file that did not change.
const guide = "# Guide\n\nRead **this** first.\n\n- one\n- two\n\n```\nmake\n```\n"

// notesAndGuide is a repository with a Markdown file that changed and one that did not.
func notesAndGuide(w *world) {
	w.t.Helper()
	w.tree.files["GUIDE.md"] = guide
	w.files(notesFile(), changed("go.mod", "a\n", "b\n"))
	w.pass(time.Second)
}

// rendered fails unless the file on the screen is this one, in this view.
func (w *world) rendered(path string, want bool) {
	w.t.Helper()
	if w.m.shown.Path != path || w.m.diff.Rendered() != want {
		w.t.Fatalf("%q is shown, rendered: %v, want %q, %v\n%s", w.m.shown.Path, w.m.diff.Rendered(), path, want, w.text())
	}
}

// TestRenderedFile reads whole files rendered: nothing in them is marked as
// changed, and a comment is on the lines of the source.
func TestRenderedFile(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, startRendered, func(w *world) {
			notesAndGuide(w)
			w.keys("2")
			w.pass(time.Second)
			w.rendered("AGENTS.md", true)
			w.want("m source", "• cake", "Write to us.")
			w.wantNot("removed", "render ·", "⚠", " +")
			for _, i := range w.m.md.Items {
				if i.Change != 0 || i.Hidden || i.Unseen {
					t.Errorf("%+v is told as changed", i)
				}
			}
			w.goes(7)
			w.keys("c")
			w.want("AGENTS.md:7-8")
			w.types("Which key?")
			w.keys("enter")
			golden(t, fmt.Sprintf("files-rendered-%d", width), w.text())
			w.keys("m")
			w.rendered("AGENTS.md", false)
			w.want("m rendered", "Which key?", "**any**")
			w.keys("m", "1")
			w.pass(time.Second)
			w.rendered("AGENTS.md", true)
			w.want("Which key?")

			w.keys("2", "f", "f")
			w.pass(time.Second)
			w.rendered("GUIDE.md", true)
			w.want("Read this first.", "• two")
			w.keys("]")
			w.rendered("GUIDE.md", true)
			w.keys("|")
			w.want("Files has one", "version")
			w.keys("w")
			w.want("this is for the source")
		})
	}
}

// TestRenderedPlace keeps the place on the way to the other tab, to another
// scope and to the other view.
func TestRenderedPlace(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, startRendered, func(w *world) {
		notesAndGuide(w)
		for _, line := range []int{7, 12} {
			w.goes(line)
			for _, k := range []string{"2", "m", "1", "m", "2", "1", "m", "2", "m", "1"} {
				w.keys(k)
				w.pass(time.Second)
				w.atLine("AGENTS.md", line)
			}
			w.rendered("AGENTS.md", true)
		}
		// Of lines that are gone it is the next one.
		w.clickOn("lines removed")
		w.keys("2")
		w.pass(time.Second)
		w.atLine("AGENTS.md", 20)

		// The scope changes beside the Files tab, and the place in both stays.
		w.keys("1")
		w.goes(12)
		w.turn("t1", false)
		w.has(changes.Since{Tree: "t1"}, reads(notesFile()))
		w.clickOn("last turn")
		w.files(notesFile())
		w.pass(time.Second)
		w.rendered("AGENTS.md", true)
		w.atLine("AGENTS.md", 12)
		w.keys("2")
		w.pass(time.Second)
		w.clickOn(" uncommitted")
		w.rendered("AGENTS.md", true)
		w.atLine("AGENTS.md", 12)
	})
	// A line far down in a block that is taller than the pane.
	in(t, 170, 12, nil, func(w *world) {
		w.files(changed("a.md", "", "# Code\n\n```\n"+numbered("line", 60)+"```\n"))
		w.keys("2")
		w.goes(43)
		w.keys("1", "m")
		w.pass(time.Second)
		w.keys("2")
		w.pass(time.Second)
		w.goes(3)
		w.m.diff.ToLine(43)
		w.want("line 40")
	})
}

// TestRenderedNewTurn has a turn begin while a file of the one before it is read
// rendered, in either tab.
func TestRenderedNewTurn(t *testing.T) {
	t.Parallel()
	in(t, 170, 30, startRendered, func(w *world) {
		notesAndGuide(w)
		w.inTurn("t1", notesFile())
		w.pass(time.Second)
		w.goes(12)
		before := w.text()
		w.turn("t2", true)
		w.pass(time.Second)
		w.inScope(changes.Since{Tree: "t1"})
		w.rendered("AGENTS.md", true)
		w.atLine("AGENTS.md", 12)
		if now := w.text(); strings.Count(now, "\n") != strings.Count(before, "\n") {
			t.Error("the screen has other rows")
		}
		w.want("● new turn")
		w.keys("2")
		w.pass(time.Second)
		w.turn("t3", true)
		w.pass(time.Second)
		w.rendered("AGENTS.md", true)
		w.atLine("AGENTS.md", 12)
	})
}

// TestRenderedNoFile has the file on the screen go away, or be something that
// has no lines, though it is named as Markdown.
func TestRenderedNoFile(t *testing.T) {
	t.Parallel()
	in(t, 170, 30, startRendered, func(w *world) { // no longer changed
		notesAndGuide(w)
		w.rendered("AGENTS.md", true)
		w.files(changed("go.mod", "a\n", "b\n"))
		w.pass(time.Second)
		w.rendered("go.mod", false)
		w.files()
		w.pass(time.Second)
		w.rendered("", false)
		w.keys("m")
		w.want("not a Markdown file")
	})
	for _, start := range []func(*Options){nil, startRendered} {
		in(t, 50, 30, start, func(w *world) {
			w.whole()
			w.disk.set(func() {
				w.disk.files = map[string]string{"b.md": "# B\n"}
				w.disk.kinds = map[string]changes.Entry{"a.md": {Kind: git.Link, To: "b.md"}}
			})
			w.files()
			w.disk.set(func() { w.disk.files = map[string]string{"b.md": "# B\n"} })
			w.keys("2")
			w.pass(time.Second)
			w.want("Symbolic link")
			w.wantNot("nothing to render", "m source", "m rendered")
			w.keys("m")
			w.want("this file has no lines to render", "Symbolic link")
			w.keys("f")
			w.pass(time.Second)
			w.rendered("b.md", start != nil)
			w.disk.set(func() { // it is a link now, and then gone
				w.disk.files = map[string]string{}
				w.disk.kinds["b.md"] = changes.Entry{Kind: git.Link, To: "c.md"}
			})
			w.pass(time.Second)
			w.want("Symbolic link", "c.md")
			w.rendered("b.md", false)
			w.wantNot("nothing to render")
		})
	}
}

// TestLateMarkdownOfTab has the blocks of a file come when the other tab is on the
// screen, and has m pressed while the file is read.
func TestLateMarkdownOfTab(t *testing.T) {
	t.Parallel()
	ended := 0
	slow := func(o *Options) {
		o.Files = slowMarkdown{o.Files, func() time.Duration { return time.Second }, &ended}
	}
	in(t, 170, 30, slow, func(w *world) {
		notesAndGuide(w)
		w.goes(12)
		w.keys("m", "2")
		if ended != 1 {
			t.Error("the blocks are still being made for the tab that was left")
		}
		w.keys("m") // the one of Changes comes in Files, which is not to be rendered
		w.pass(3 * time.Second)
		w.rendered("AGENTS.md", false)
		w.atLine("AGENTS.md", 12)
		w.want("m rendered")
		w.keys("m", "1", "m") // and the other way round
		w.pass(3 * time.Second)
		w.rendered("AGENTS.md", false)
		w.want("+1") // what is there is the diff
		w.keys("2", "m", "1", "2", "1")
		w.pass(5 * time.Second)
		w.rendered("AGENTS.md", true)
		if w.m.md.Items == nil || w.m.shown != w.m.byPath["AGENTS.md"] {
			t.Error("Changes has the file of the other tab")
		}
	})
	in(t, 170, 30, slow, func(w *world) { // written to again and again, the source never is seen
		notesAndGuide(w)
		w.keys("2", "m")
		w.pass(3 * time.Second)
		w.rendered("AGENTS.md", true)
		w.goes(12)
		w.guard = func(tea.Msg) func() {
			return func() {
				if !w.m.diff.Rendered() || strings.Contains(w.text(), "**any**") {
					t.Fatalf("the source is shown:\n%s", w.text())
				}
			}
		}
		for i := range 5 {
			w.whole(changed("AGENTS.md", oldNotes, strings.Repeat("Above.\n\n", i+1)+newNotes))
			for range 13 {
				w.pass(100 * time.Millisecond)
			}
		}
		for range 30 {
			w.pass(100 * time.Millisecond)
		}
		w.atLine("AGENTS.md", 22)
	})
	in(t, 170, 30, slow, func(w *world) { // m while it is read
		notesAndGuide(w)
		w.keys("2")
		w.goes(12)
		w.wait = 2 * time.Second
		w.whole(changed("AGENTS.md", oldNotes, "Above.\n\n"+newNotes))
		for range 25 {
			w.pass(100 * time.Millisecond)
		}
		w.keys("m") // which is done before the file is read
		seen := false
		w.guard = func(tea.Msg) func() {
			return func() {
				if seen = seen || w.m.diff.Rendered(); seen && !w.m.diff.Rendered() {
					t.Fatalf("the source is shown once more:\n%s", w.text())
				}
			}
		}
		for range 150 {
			w.pass(100 * time.Millisecond)
		}
		w.rendered("AGENTS.md", true)
		w.atLine("AGENTS.md", 14)
	})
}
