package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/text"
)

const (
	keptOne = "kept the comment: a reply came in meanwhile"
	keptTwo = "kept 2 comments: replies came in meanwhile"
)

// twoSent has two comments that were sent, with the cursor on the first.
func twoSent(t *testing.T, w, h int, f func(w *world)) {
	t.Helper()
	in(t, w, h, nil, func(w *world) {
		w.files(shop()...)
		w.sends("sum := 0", "SKU ==")
		w.toSent()
		f(w)
	})
}

// toSent puts the cursor on the first comment that was sent.
func (w *world) toSent() {
	w.t.Helper()
	w.toLine("sum := 0")
	w.keys("j")
	if _, ok := w.m.diff.OnSent(); !ok {
		w.t.Fatalf("the cursor is on no comment that was sent:\n%s", w.text())
	}
}

// TestDismissAllMeetsReply keeps what got a reply while the user was asked.
func TestDismissAllMeetsReply(t *testing.T) {
	t.Parallel()
	twoSent(t, 170, 40, func(w *world) {
		w.keys("C", "D")
		w.replies("sent 2", "while one is asked")
		w.pass(looks)
		w.keys("D")
		w.want(keptOne, "sent 2")
		w.wantRecords("sent 2")
		w.pass(noticeTime)
		w.keys("D", "D")
		w.wantNot("kept")
		w.wantRecords()
	})
}

// TestDismissAllMeetsReplies tells of all that stay, whether or not their reply
// was read from the file by then.
func TestDismissAllMeetsReplies(t *testing.T) {
	t.Parallel()
	twoSent(t, 170, 40, func(w *world) {
		w.keys("C", "D")
		w.replies("sent 1", "while one is asked")
		w.pass(looks)
		w.replies("sent 2", "not read yet")
		w.keys("D")
		w.want(keptTwo)
		w.wantRecords("sent 1", "sent 2")
		w.pass(noticeTime)
		w.keys("D", "D")
		w.want("dismissed 2 comments")
		w.wantRecords()
	})
}

// TestDismissOneByOne has a reply come in below what was said of the comment
// before. However fast d is pressed again, the comment stays until the user had
// the time to see why.
func TestDismissOneByOne(t *testing.T) {
	t.Parallel()
	twoSent(t, 170, 40, func(w *world) {
		w.keys("C", "d")
		w.want("dismissed the comment")
		w.replies("sent 2", "just now")
		w.pass(looks)
		w.want("dismissed the comment")
		for range 40 {
			w.keys("d")
			w.want(keptOne)
			w.pass(50 * time.Millisecond)
		}
		w.wantRecords("sent 2")
		w.pass(noticeTime)
		w.keys("d")
		w.wantRecords()
	})
}

// TestDismissAfterNotice takes one press once the user was told, without the reply
// being opened, and also when the next reply is told of right after.
func TestDismissAfterNotice(t *testing.T) {
	t.Parallel()
	twoSent(t, 170, 40, func(w *world) {
		w.replies("sent 1", "one")
		w.pass(time.Second)
		w.want("reply to cart.go:29")
		w.replies("sent 2", "two")
		w.pass(time.Second)
		w.want("reply to cart.go:40")
		w.pass(noticeTime)
		w.keys("d")
		w.want("dismissed the comment")
		w.keys("C", "j", "d")
		w.want("dismissed the comment")
		w.wantRecords()
	})
}

// TestNoticeCutShort does not count what a key took away at once.
func TestNoticeCutShort(t *testing.T) {
	t.Parallel()
	twoSent(t, 170, 40, func(w *world) {
		w.replies("sent 1", "one")
		w.pass(time.Second)
		w.want("reply to cart.go:29")
		w.keys("j", "k")
		w.pass(messageTime)
		w.toSent()
		w.keys("d")
		w.want(keptOne)
		w.wantRecords("sent 1", "sent 2")
	})
}

// TestNoticeBelowSend does not count what the send said in the same moment.
func TestNoticeBelowSend(t *testing.T) {
	t.Parallel()
	twoSent(t, 170, 40, func(w *world) {
		w.writes("Total()", "third")
		w.replies("sent 1", "during the send")
		w.keys("s")
		w.pass(messageTime)
		w.want("replied")
		w.toSent()
		w.keys("d")
		w.want(keptOne)
	})
}

// TestReadReply takes one press for a reply that nobody told of, once it was open
// for a moment.
func TestReadReply(t *testing.T) {
	t.Parallel()
	missed := func(w *world) {
		w.toLine("Total()")
		w.keys("c")
		w.types("half")
		w.replies("sent 1", "It starts at zero.")
		w.pass(looks)
		w.keys("esc", "esc")
		w.pass(messageTime)
	}
	for name, c := range map[string]struct {
		read func(w *world)
		goes bool
	}{
		"not opened":       {func(w *world) { w.toSent(); w.pass(time.Minute) }, false},
		"opened":           {func(w *world) { w.toSent(); w.keys("enter"); w.pass(noticeTime) }, true},
		"opened too short": {func(w *world) { w.toSent(); w.keys("enter"); w.pass(noticeTime / 2) }, false},
		"opened before":    {func(w *world) { w.toSent(); w.keys("enter"); w.pass(noticeTime); w.keys("enter") }, true},
		"listed":           {func(w *world) { w.keys("C", "j"); w.pass(time.Minute) }, false},
		"opened there":     {func(w *world) { w.keys("C", "j", "l"); w.pass(noticeTime) }, true},
		"behind the list": {func(w *world) {
			w.toSent()
			w.keys("enter", "C")
			w.pass(time.Minute)
			w.keys("esc")
		}, false},
		"behind the pull request": {func(w *world) {
			w.toSent()
			w.keys("enter", "3")
			w.pass(time.Minute)
			w.keys("1")
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			twoSent(t, 170, 44, func(w *world) {
				missed(w)
				c.read(w)
				w.keys("d")
				if c.goes {
					w.want("dismissed the comment")
					w.wantRecords("sent 2")
				} else {
					w.want(keptOne)
					w.wantRecords("sent 1", "sent 2")
				}
			})
		})
	}
}

// TestReplyOutOfSight does not count a reply that is open below the screen.
func TestReplyOutOfSight(t *testing.T) {
	t.Parallel()
	for _, listed := range []bool{false, true} {
		twoSent(t, 124, 30, func(w *world) {
			w.replies("sent 1", numbered("word", 60))
			w.pass(looks)
			w.pass(messageTime)
			open := []string{"enter"}
			if listed {
				open = []string{"C", "l"}
			}
			w.keys(open...)
			w.keys("y") // something else is said
			w.replies("sent 1", "the end")
			w.pass(looks)
			w.pass(messageTime)
			w.wantNot("the end")
			w.keys("d")
			w.want(keptOne)
			w.pass(messageTime)
			w.wantRecords("sent 1", "sent 2")
		})
	}
}

// TestReplyIntoOpen does not take a reply for read that came into an open comment
// while the user was asked something.
func TestReplyIntoOpen(t *testing.T) {
	t.Parallel()
	twoSent(t, 170, 44, func(w *world) {
		w.replies("sent 1", "first")
		w.pass(looks)
		w.pass(messageTime)
		w.keys("C", "l")
		w.pass(messageTime)
		w.keys("D")
		w.replies("sent 1", "second")
		w.run(w.m.loadSent()) // found at once
		w.settle()
		w.pass(askTime - time.Millisecond)
		w.want("second", "D dismiss all 2")
		w.keys("D")
		w.want(keptOne)
		w.wantRecords("sent 1")
	})
}

// TestNoticeBehindEditor does not count what was said while the editor had the
// screen.
func TestNoticeBehindEditor(t *testing.T) {
	t.Parallel()
	twoSent(t, 170, 40, func(w *world) {
		id, _ := w.m.diff.OnSent()
		w.m.sent.unnoticed.add(id)
		w.m.opening = true
		w.run(w.m.tellKept([]string{id}))
		w.send(tea.FocusMsg{})
		w.want(keptOne)
		w.pass(messageTime / 2)
		w.m.opening = false
		w.keys("d")
		w.want(keptOne)
	})
}

// TestReplyFromBeforeGoes takes one press for a reply that was there at the start.
func TestReplyFromBeforeGoes(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, func(o *Options) { hasReplied(t, o) }, func(w *world) {
		w.files(shop()...)
		w.keys("C", "j")
		if !strings.Contains(w.text(), "from before") {
			t.Fatal(w.text())
		}
		w.keys("d")
		w.want("dismissed the comment")
		w.wantRecords()
	})
}

// loads has what the file of the comments that were sent has read at once.
func (w *world) loads() {
	w.t.Helper()
	w.run(w.m.loadSent())
	w.settle()
}

// TestReplyWhileReading counts anew for a reply below one that was read.
func TestReplyWhileReading(t *testing.T) {
	t.Parallel()
	twoSent(t, 170, 44, func(w *world) {
		w.replies("sent 1", "first")
		w.loads()
		w.pass(messageTime)
		w.keys("enter")
		w.pass(messageTime)
		w.replies("sent 1", "second")
		w.loads()
		w.want("second")
		w.keys("d")
		w.want(keptOne)
		w.wantRecords("sent 1", "sent 2")
	})
}

// TestReplyWhileTold does not take what is said of one reply for the next.
func TestReplyWhileTold(t *testing.T) {
	t.Parallel()
	twoSent(t, 170, 44, func(w *world) {
		w.run(w.m.say(text.Const("something else")))
		w.replies("sent 1", "first")
		w.loads()
		w.keys("d")
		w.want(keptOne)
		w.pass(noticeTime * 9 / 10)
		w.replies("sent 1", "second")
		w.loads()
		w.pass(noticeTime / 5)
		w.keys("d")
		w.want(keptOne)
		w.wantRecords("sent 1", "sent 2")
	})
}

// TestHeldDismiss has d pressed before the reply came in, and held until the file
// is read.
func TestHeldDismiss(t *testing.T) {
	t.Parallel()
	for _, open := range []bool{false, true} {
		twoSent(t, 170, 44, func(w *world) {
			if open {
				w.replies("sent 1", "first")
				w.loads()
				w.pass(messageTime)
				w.keys("enter")
				w.pass(messageTime)
			}
			for _, k := range []string{"f", "F", "d"} { // with no time to read
				w.take(keyPress(k))
			}
			if len(w.m.held) == 0 {
				t.Fatal("no key is held")
			}
			w.replies("sent 1", "after d")
			r, err := w.m.sent.store.Load(context.Background())
			w.take(sentLoadedMsg{r, err})
			time.Sleep(2 * noticeTime)
			w.settle()
			if len(w.m.held) > 0 {
				t.Fatal("keys are held still")
			}
			w.want(keptOne)
			w.wantRecords("sent 1", "sent 2")
		})
	}
}

// TestKeptByFile has the reply noticed also when only the file had it.
func TestKeptByFile(t *testing.T) {
	t.Parallel()
	twoSent(t, 170, 40, func(w *world) {
		w.replies("sent 1", "not read yet")
		w.keys("d")
		w.want(keptOne)
		w.toSent()
		w.keys("d")
		w.want(keptOne)
		w.wantRecords("sent 1", "sent 2")
	})
}

// TestReplyWithNewComment keeps a comment of another rexiew that has a reply when
// it is first seen, unless that is at the start.
func TestReplyWithNewComment(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		hasReplied(t, &Options{Sent: w.record})
		w.pass(looks)
		w.keys("C", "j", "d")
		w.want(keptOne)
		w.wantRecords("from before")
	})
}
