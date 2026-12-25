package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/babarot/rexiew/internal/comment"
)

// replies has the agent reply to the comment that was sent and says so, as
// rexiew reply does, which this rexiew has not read yet.
func (w *world) replies(to, says string) {
	w.t.Helper()
	ctx := context.Background()
	r, err := w.record.other.Load(ctx)
	if err != nil {
		w.t.Fatal(err)
	}
	s := comment.NewSet(time.Now)
	s.Take(r)
	for _, i := range s.List(nil) {
		if i.Text == to {
			if _, err := w.record.other.Reply(ctx, i.Ref(), i.Sent.Block, says); err != nil {
				w.t.Fatal(err)
			}
			return
		}
	}
	w.t.Fatalf("%q was not sent", to)
}

// looks is the time in which a reply is found, and not so long that what is told
// of it is over.
const looks = 1500 * time.Millisecond

func TestReplyShows(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 44, nil, func(w *world) {
			w.files(shop()...)
			w.sends("sum := 0", "SKU ==")
			w.toLine("Total()")
			line := w.cursorLine()
			w.wantNot("repl")
			w.replies("sent 1", "It starts at zero.\nThat is right.")
			w.pass(looks)
			w.want("reply to cart.go:29", "replied")
			w.wantNot("It starts at zero", "lists")
			if got := w.cursorLine(); got != line {
				t.Errorf("the cursor went from %q to %q", line, got)
			}
			w.pass(messageTime)
			w.wantNot("reply to")

			w.toLine("sum := 0")
			w.keys("j", "enter")
			w.want("─ reply 00:00 ─", "It starts at zero.", "That is right.", "no change")
			golden(t, fmt.Sprintf("replies-%d", width), w.text())
			w.replies("sent 1", "One more thing.")
			w.pass(looks)
			w.want("That is right.", "One more thing.")
			w.wantRecords("sent 1", "sent 2")
		})
	}
}

// TestReplyTold tells of replies when nothing else is in that row.
func TestReplyTold(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.sends("sum := 0", "SKU ==")
		w.replies("sent 1", "one")
		w.replies("sent 2", "two")
		w.pass(looks)
		w.want("2 replies arrived")
		// Those that come right after take its place.
		w.replies("sent 2", "three")
		w.pass(looks)
		w.want("reply to cart.go:40")
		w.pass(messageTime)

		w.toLine("Total()")
		w.keys("c")
		w.types("half")
		w.replies("sent 1", "while one writes")
		w.pass(looks)
		w.wantNot("reply to")
		w.want("half")
		w.keys("esc", "esc")
		w.pass(messageTime)

		w.keys("C", "D")
		w.replies("sent 1", "while one is asked")
		w.pass(looks)
		w.want("D dismiss all 2")
		w.wantNot("reply to")
		w.keys("esc", "esc")
		w.pass(messageTime)

		// Of a file that is not on the screen.
		w.keys("f")
		w.replies("sent 1", "elsewhere")
		w.pass(looks)
		w.want("reply to cart.go:29 · C lists it")
	})
}

// TestReplyFromBefore tells of no reply that was there at the start.
func TestReplyFromBefore(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, func(o *Options) { hasReplied(t, o) }, func(w *world) {
		w.files(shop()...)
		w.want("replied")
		w.wantNot("reply to", "arrived")
	})
}

// hasReplied has a comment from before with a reply.
func hasReplied(t *testing.T, o *Options) {
	t.Helper()
	record, ok := o.Sent.(*notes)
	if !ok {
		t.Fatalf("what was sent is in %T", o.Sent)
	}
	f := shop()[1]
	set, rows := comment.NewSet(time.Now), textOf(f).Rows
	set.Save(set.Page(uncommitted, commented(f), rows).Start(len(rows)-3, len(rows)-3, nil), "from before")
	sent := comment.NewSet(time.Now)
	by := comment.Sent{Send: "K7QM2XRA", At: time.Now(), To: "claude · cart", Block: "block:1"}
	records := comment.Records(set.List(nil), by, comment.Now{View: uncommitted, Files: []comment.File{commented(f)}})
	for _, c := range records {
		sent.Add(c)
	}
	c, _ := sent.Unsaved()
	if _, err := record.other.Save(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if _, err := record.other.Reply(context.Background(), records[0].Ref(), "block:1", "said before"); err != nil {
		t.Fatal(err)
	}
}

// TestDismissMeetsReply keeps a comment that got a reply the user has not seen.
func TestDismissMeetsReply(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.sends("sum := 0", "SKU ==")
		w.toLine("sum := 0")
		w.keys("j")
		w.replies("sent 1", "not seen")
		w.keys("d")
		w.pass(0)
		w.want("kept the comment: a reply came in meanwhile", "replied")
		w.wantRecords("sent 1", "sent 2")
		w.pass(messageTime)
		w.toLine("sum := 0")
		w.keys("j", "d")
		w.want("dismissed the comment")
		w.pass(looks)
		w.wantRecords("sent 2")
		w.wantNot("kept the comment", "sent 1")

		w.replies("sent 2", "nor this")
		w.keys("C", "D", "D")
		w.pass(0)
		w.want("kept the comment: a reply came in meanwhile")
		w.wantRecords("sent 2")
	})
}

// TestReplyListed reads replies in the list, also those to comments that are
// nowhere else.
func TestReplyListed(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 44, func(o *Options) { o.Settings.Diff.SentComments = false }, func(w *world) {
			w.files(shop()...)
			w.sends("sum := 0", "SKU ==")
			w.keys("C")
			w.wantNot("repl")
			w.replies("sent 1", "It starts at zero.\n\nThat is right.")
			w.pass(looks)
			w.pass(messageTime)
			w.want("replied")
			w.wantNot("It starts at zero", "l open") // the send is chosen
			w.keys("j")
			w.want("l open")
			w.keys("l")
			w.want("reply 00:00", "It starts at zero.", "That is right.", "h fold")
			golden(t, fmt.Sprintf("replies-list-%d", width), w.text())
			w.keys("j")
			w.want("It starts at zero.")
			w.wantNot("l open", "h fold")
			w.keys("l")
			w.want("no reply yet")
			w.keys("k", "h")
			w.wantNot("It starts at zero.")
			w.files(shop()[0]) // the file is no change any more
			w.keys("l")
			w.want("That is right.")
			w.keys("d")
			w.want("dismissed the comment")
			w.wantNot("That is right.")
		})
	}
}

// TestLongReplyListed goes through a reply that is higher than the list.
func TestLongReplyListed(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for n := range 60 {
		fmt.Fprintf(&b, "line %d.\n", n)
	}
	for _, by := range []string{"pgdown", "ctrl+d", "wheel"} {
		in(t, 124, 30, nil, func(w *world) {
			w.files(shop()...)
			w.sends("sum := 0", "SKU ==")
			w.replies("sent 1", b.String())
			w.pass(looks)
			w.keys("C", "j", "l")
			seen := map[int]bool{}
			for range 80 {
				for n := range 60 {
					if strings.Contains(w.text(), fmt.Sprintf(" line %d. ", n)) {
						seen[n] = true
					}
				}
				if by == "wheel" {
					x, y := w.at("Comments (")
					w.wheel(x, y+3, 1)
				} else {
					w.keys(by)
				}
			}
			p, ok := w.m.over.(*commentsPopup)
			if len(seen) != 60 || !ok || p.pick().Text != "sent 2" {
				t.Errorf("%s: %d of 60 lines were seen, and %q is chosen", by, len(seen), p.pick().Text)
			}
			w.want("sent 2")
			w.keys("k")
			w.want("line 0.")
		})
	}
}

// readsLong has a long list of sent comments, of which the second has a reply that is
// higher than the list, read to its end.
func readsLong(t *testing.T, f func(w *world)) {
	t.Helper()
	in(t, 124, 30, nil, func(w *world) {
		w.files(changed("a.txt", "", numbered("text", 30)))
		var lines []string
		for n := range 20 {
			lines = append(lines, fmt.Sprintf("text %d", n+2))
		}
		w.sends(lines...)
		w.replies("sent 2", numbered("word", 60))
		w.pass(looks)
		w.pass(messageTime)
		w.keys("C", "j", "l", "j", "l")
		for range 10 {
			if strings.Contains(w.text(), "word 60") {
				break
			}
			w.keys("pgdown")
		}
		w.want("word 60")
		f(w)
	})
}

// TestDismissWhileReading has the next one in sight, as d once more is for that.
func TestDismissWhileReading(t *testing.T) {
	t.Parallel()
	readsLong(t, func(w *world) {
		w.keys("d")
		p, ok := w.m.over.(*commentsPopup)
		if !ok || p.pick().Text != "sent 3" {
			t.Fatalf("the list has %+v", w.m.over)
		}
		w.want("▎  a.txt:4           no change      sent 3")
	})
}

// TestReplyAboveReading keeps what one reads in the list where it is.
func TestReplyAboveReading(t *testing.T) {
	t.Parallel()
	readsLong(t, func(w *world) {
		w.replies("sent 1", "first")
		w.pass(looks)
		w.pass(messageTime)
		w.keys("k", "l", "j")
		for !strings.Contains(w.text(), "word 40") {
			w.keys("pgdown")
		}
		_, at := w.at("word 40")
		w.replies("sent 1", "a\nb\nc")
		w.pass(looks)
		w.pass(messageTime)
		if _, now := w.at("word 40"); now != at {
			t.Errorf("it went from row %d to %d", at, now)
		}
	})
}
