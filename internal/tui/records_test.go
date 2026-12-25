package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/comment"
)

// wantRecords fails unless these are what the file of the comments that were
// sent has.
func (w *world) wantRecords(want ...string) {
	w.t.Helper()
	r, err := w.record.other.Load(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	s := comment.NewSet(time.Now)
	s.Take(r)
	if got := texts(s); !slices.Equal(got, want) {
		w.t.Fatalf("the file of what was sent has %q, want %q", got, want)
	}
}

// sends writes comments and sends them.
func (w *world) sends(lines ...string) {
	w.t.Helper()
	for n, l := range lines {
		w.writes(l, fmt.Sprintf("sent %d", n+1))
	}
	w.keys("s")
	w.pass(messageTime)
}

// TestSentStays has a comment that was sent below its line, tells what became
// of that, and has it go when it is dismissed.
func TestSentStays(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 44, nil, func(w *world) {
			files := shop()
			w.files(files...)
			w.sends("sum := 0", "SKU ==")
			w.want("no change", "sent 1", "sent 2")
			w.wantNot("●1", "dismiss")
			w.wantKept()
			w.wantRecords("sent 1", "sent 2")

			rewritten := strings.Replace(newCart, "sum := 0", "total := 1.5", 1)
			files[1] = changed("cart/cart.go", oldCart, rewritten)
			w.files(files...)
			w.want("lines changed", "file changed")
			w.wantNot("stale", "followed")

			w.toLine("total := 1.5")
			w.keys("j")
			w.want("enter open", "d dismiss")
			w.keys("enter")
			w.want("enter fold", "> sum := 0", "cart.go:29")
			golden(t, fmt.Sprintf("records-%d", width), w.text())
			w.keys("e")
			w.want("opened cart/cart.go:29")
			w.keys("enter")
			w.wantNot("> sum := 0")

			// What is left to say is a comment of its own, on the same line.
			w.keys("c")
			w.types("and now?")
			w.keys("enter")
			w.wantTexts("and now?")
			w.want("and now?", "lines changed")
			w.keys("d", "d")
			w.want("comment deleted")

			w.toLine("total := 1.5")
			w.keys("d")
			w.want("no comment here")
			w.keys("j", "d")
			w.want("dismissed the comment")
			w.wantNot("lines changed")
			w.wantRecords("sent 2")
			w.keys("Q")
			if !w.quit {
				t.Error("it asks for what was sent")
			}
			w.wantRecords("sent 2")
		})
	}
}

// TestSentIsBack has what was sent there after a restart, but for the text the
// agent got.
func TestSentIsBack(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, func(o *Options) {
		record, ok := o.Sent.(*notes)
		if !ok {
			t.Fatalf("what was sent is in %T", o.Sent)
		}
		f := shop()[1]
		set, rows := comment.NewSet(time.Now), textOf(f).Rows
		set.Save(set.Page(uncommitted, commented(f), rows).Start(len(rows)-3, len(rows)-3, nil), "from before")
		now := comment.Now{View: uncommitted, Files: []comment.File{commented(f)}}
		sent := comment.NewSet(time.Now)
		for _, c := range comment.Records(set.List(nil), comment.Sent{Send: "one", At: time.Now().Add(-26 * time.Hour), To: "claude · cart"}, now) {
			sent.Add(c)
		}
		c, _ := sent.Unsaved()
		if _, err := record.other.Save(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}, func(w *world) {
		w.files(shop()...)
		w.want("→ sent Dec 30 22:00 · no change  from before", "● 0 unsent comments")
		w.wantNot("back")
		w.keys("C")
		w.want("Comments (0) · sent 1", "Dec 30 22:00  → claude · cart  1 comment", "D dismiss all 1")
		w.wantNot("copy again")
		w.keys("y")
		w.want("sent before rexiew was started")
		w.keys("j", "enter")
		w.want("enter open")
	})
}

// TestSentHidden shows what was sent in the list alone.
func TestSentHidden(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, func(o *Options) { o.Settings.Diff.SentComments = false }, func(w *world) {
		w.files(shop()...)
		w.sends("sum := 0")
		w.wantNot("sent 1")
		w.keys("C", "j")
		w.want("Comments (0) · sent 1", "no change")
		w.keys("enter")
		w.wantNot("not shown", "Comments (0)")
		if c, _ := w.m.diff.Cursor(); !strings.Contains(w.m.lines.Rows[c.Row].Text, "sum := 0") {
			t.Errorf("the cursor is on %q", w.m.lines.Rows[c.Row].Text)
		}
		w.config("[diff]\nsent_comments = true\n")
		w.want("→ sent ", "sent 1")
		w.config("[diff]\nsent_comments = false\n")
		w.wantNot("→ sent ")
	})
}

// TestDismissAll takes only what it told the number of.
func TestDismissAll(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.sends("sum := 0", "SKU ==")
		w.writes("Total()", "unsent")
		w.keys("C", "D")
		w.want("D dismiss all 2", "esc keep")
		w.keys("esc")
		w.want("kept the sent comments", "sent 2")
		w.keys("D")

		f := shop()[1]
		other, rows := comment.NewSet(time.Now), textOf(f).Rows
		other.Save(other.Page(uncommitted, commented(f), rows).Start(0, 0, nil), "of another")
		sent := comment.NewSet(time.Now)
		for _, c := range comment.Records(other.List(nil), comment.Sent{Send: "two", At: time.Now(), To: "codex"}) {
			sent.Add(c)
		}
		c, _ := sent.Unsaved()
		if _, err := w.record.other.Save(context.Background(), c); err != nil {
			t.Fatal(err)
		}
		w.pass(1500 * time.Millisecond)
		w.want("sent 3", "D dismiss all 2")
		w.keys("D")
		w.want("dismissed 2 comments", "sent 1", "of another", "unsent")
		w.wantRecords("of another")
		w.wantKept("unsent")
	})
}

// TestCannotRecord sends all the same, once, and keeps what was sent as soon as
// that works.
func TestCannotRecord(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.record.err = errors.New("no room")
		w.sendsNow("sum := 0")
		w.want("sent 1 comment to claude · could not keep the sent comments: no room")
		w.wantKept()
		w.wantRecords()
		w.pass(messageTime)
		w.want("→ sent ")
		w.record.err = nil
		w.pass(saveRetry)
		w.wantRecords("sent 1")
		w.keys("s")
		w.want("no comments yet")
		w.wantSent(claude.ID, []string{"sent 1"})
	})
}

func (w *world) sendsNow(line string) {
	w.t.Helper()
	w.writes(line, "sent 1")
	w.keys("s")
}

// TestDismissAtEnd saves what was dismissed right before the end, and does not
// have the comments wait or fail for it.
func TestDismissAtEnd(t *testing.T) {
	t.Parallel()
	for _, fails := range []bool{false, true} {
		in(t, 170, 40, func(o *Options) { o.Settings.Agent.FocusAfterSend = false }, func(w *world) {
			w.files(shop()...)
			w.sends("sum := 0")
			w.record.wait, w.notes.wait = time.Second, time.Second
			w.keys("n", "d")
			w.toLine("Total()")
			w.keys("c")
			w.types("last")
			if fails {
				w.record.err = errors.New("no room")
			}
			if err, cut := w.m.finish(context.Background(), io.Discard); err != nil || cut != nil {
				t.Errorf("finish gave %v, %v", err, cut)
			}
			w.wantKept("last")
			if fails {
				w.wantRecords("sent 1")
			} else {
				w.wantRecords()
			}
		})
	}
}

// TestRecordOfLastSend keeps what a send had sent when the program ended.
func TestRecordOfLastSend(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("sum := 0", "sent 1")
		w.rex.pasting = time.Second
		w.keys("s")
		if err, cut := w.m.finish(context.Background(), io.Discard); err != nil || cut != nil {
			t.Errorf("finish gave %v, %v", err, cut)
		}
		w.wantKept()
		w.wantRecords("sent 1")
	})
}
