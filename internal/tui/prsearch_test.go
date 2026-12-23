package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/forge"
)

// TestPRRefusedKeys drops what was typed for a comment, a search or a line that
// the PR tab does not have, from its list and from its text.
func TestPRRefusedKeys(t *testing.T) {
	t.Parallel()
	for key, says := range map[string]string{
		"c": "only a comment that is on a line now", "ctrl+f": "nothing to find here", ":": "no lines here",
		"B": "the PR sets what it compares with",
	} {
		for _, inList := range []bool{true, false} {
			in(t, 170, 50, nil, func(w *world) {
				w.openPR(shopPR())
				if w.m.pr.inList != inList {
					w.keys("tab")
				}
				w.keys(key)
				w.types("sq12dy")
				w.want(says)
				if w.quit || !w.m.pr.open || w.m.out.busy() || w.m.over != nil || len(w.copied) > 0 || len(w.m.held) > 0 {
					t.Errorf("%s, in the list %v: what was typed was done: quit %v, open %v, over %T, held %v", key, inList, w.quit, w.m.pr.open, w.m.over, w.m.held)
				}
				w.pass(messageTime)
				w.keys("2")
				if w.m.pr.open || w.m.tab != filesTab {
					t.Errorf("%s, in the list %v: keys do not work once the message is gone", key, inList)
				}
			})
		}
	}
}

// TestPRLateRefusal goes on dropping what is typed after a comment that was
// waited for is given up.
func TestPRLateRefusal(t *testing.T) {
	t.Parallel()
	in(t, 124, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.toThread("cart.go:31")
		w.keys("c", "enter")
		w.clickOn("branch")
		w.keys("3", "c")
		if !w.m.trip.typed {
			t.Fatal("it is not waited for")
		}
		w.pass(visitLimit)
		w.want("the lines of this comment could not be shown in time")
		w.types("sq2")
		if w.quit || w.m.out.busy() || w.m.tab != changesTab || w.m.set.Len() != 1 {
			t.Errorf("what was typed was done: quit %v, tab %v, %d comments", w.quit, w.m.tab, w.m.set.Len())
		}
	})
}

// TestSearchFromPR leaves the PR tab for what was found, and comes back to the
// same comment.
func TestSearchFromPR(t *testing.T) {
	t.Parallel()
	for _, below := range []string{"1", "2"} {
		in(t, 170, 50, nil, func(w *world) {
			w.openPR(shopPR())
			w.tree.mu.Lock()
			w.tree.files["LICENSE"] = numbered("term", 60)
			w.tree.mu.Unlock()
			w.whole(shop()...)
			w.keys(below, "3")
			w.toThread("cart.go:31")

			w.search("term 47")
			w.keys("esc")
			if !w.m.pr.open {
				t.Fatal("a search that was closed left the PR tab")
			}
			w.finds("term 47")
			w.want("opened in Files: it has no changes")
			w.atLine("LICENSE", 47)
			w.keys("3")
			w.want("This can overflow.")

			// A file that changed opens in Changes, whatever tab is below.
			w.finds("sum += it.Price")
			w.atLine("cart/cart.go", 31)
			if w.m.tab != changesTab || w.m.pr.open {
				t.Errorf("over %s it opened in tab %v, PR %v", below, w.m.tab, w.m.pr.open)
			}
			w.keys("3")
			w.want("This can overflow.")
		})
	}
}

// TestPROverBar has the PR tab opened with the bar open, and none left when one
// is back.
func TestPROverBar(t *testing.T) {
	t.Parallel()
	for _, open := range []string{"ctrl+f", ":"} {
		in(t, 170, 50, nil, func(w *world) {
			w.openPR(shopPR())
			w.keys("1", open)
			if w.m.bar == nil {
				t.Fatal("the bar does not open")
			}
			w.clickOn("3 PR")
			if !w.m.pr.open || w.m.bar != nil {
				t.Fatalf("PR %v, bar %v", w.m.pr.open, w.m.bar)
			}
			w.keys("1")
			w.types("j") // for the cursor again
			if w.m.bar != nil || w.m.tab != changesTab {
				t.Errorf("bar %v, tab %v", w.m.bar, w.m.tab)
			}
		})
	}
}

// TestQuoteLooksForFile begins a comment on a file that the list of Files does
// not have yet. What is typed meanwhile is kept for it.
func TestQuoteLooksForFile(t *testing.T) {
	t.Parallel()
	in(t, 170, 50, nil, func(w *world) {
		pr := shopPR()
		pr.Threads[0].Path = forge.ParsePath("plain.txt")
		pr.Threads[0].Start, pr.Threads[0].Line = 4, 4
		w.openPR(pr)
		w.disk.set(func() { delete(w.disk.files, "plain.txt") })
		w.keys("2", "3")
		w.disk.mu.Lock() // it is written, and nobody was told yet
		w.disk.files["plain.txt"] = numbered("plain", 9)
		w.disk.mu.Unlock()
		w.toThread("plain.txt:4")
		w.wait = 100 * time.Millisecond
		w.keys("c")
		w.types("qs1")
		for range 20 {
			w.pass(200 * time.Millisecond)
		}
		d, ok := w.m.diff.Writing()
		if !ok || !strings.HasSuffix(d.Text, "qs1") || w.quit || w.m.tab != filesTab {
			t.Errorf("open %v, %q, quit %v, tab %v:\n%s", ok, d.Text, w.quit, w.m.tab, w.text())
		}
	})
}

// TestNewerWhileInPR goes to Files when what was read since Changes was on the
// screen has other lines of the file, or none.
func TestNewerWhileInPR(t *testing.T) {
	t.Parallel()
	rewritten := "// one more\n" + newCart
	for name, c := range map[string]struct {
		file changes.File
		text string
		says string
		line int
	}{
		"written to": {changed("cart/cart.go", oldCart, rewritten), rewritten, "opened in Files: its changes are still being read", 32},
		"committed":  {changed("a.go", "a\n", "b\n"), newCart, "opened in Files: it has no changes", 31},
	} {
		in(t, 170, 50, nil, func(w *world) {
			w.openPR(shopPR())
			w.keys("2", "3")
			w.tree.mu.Lock()
			w.tree.files["cart/cart.go"] = c.text
			w.tree.mu.Unlock()
			w.files(c.file)
			w.finds("sum += it.Price")
			w.want(c.says)
			w.atLine("cart/cart.go", c.line)
			w.keys("3")
			w.toThread("cart.go:31")
			w.keys("c")
			if _, ok := w.m.diff.Writing(); !ok || !strings.Contains(w.cursorLine(), "sum += it.Price") {
				t.Errorf("%s: a comment is written %v, on %q", name, ok, w.cursorLine())
			}
		})
	}
}

// TestVisitIsOver has the next read of the changes know nothing of a visit to
// the file that was on the screen already.
func TestVisitIsOver(t *testing.T) {
	t.Parallel()
	in(t, 170, 50, nil, func(w *world) {
		w.openPR(shopPR())
		w.toThread("cart.go:31")
		w.keys("enter")
		w.atLine("cart/cart.go", 31)
		w.files(changed("zz.go", "a\n", "b\n"))
		w.want("zz.go")
		w.wantNot("stays where it was")
	})
}
