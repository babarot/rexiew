package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/changes"
	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/git"
	"github.com/babarot/rexiew/internal/send"
)

// TestSend sends to the only agent here, and has nothing left after it.
func TestSend(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, func(o *Options) { o.Settings.Agent.ReviewPrefix = "Please look at these." }, func(w *world) {
			w.files(shop()...)
			w.writes("Remove(sku string)", "use slices")
			w.writes("Total()", "and here")
			w.keys("s")
			w.want("sent 2 comments to claude")
			w.wantSent(claude.ID, []string{"Please look at these.", "Worktree: /shop", "cart/cart.go:38", "use slices", "and here", "+func (c *Cart) Remove"})
			w.wantTexts()
			w.wantKept()
			if len(w.rex.focused) != 1 || w.rex.focused[0] != claude.ID {
				t.Errorf("the focus went to %q", w.rex.focused)
			}
			if w.quit {
				t.Error("it quit")
			}
			w.keys("s")
			w.want("no comments yet")
			w.wantSent(claude.ID, []string{"use slices"})
		})
	}
}

// TestSendStays has the focus stay where it is.
func TestSendStays(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, func(o *Options) { o.Settings.Agent.FocusAfterSend = false }, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.keys("s")
		w.want("sent 1 comment to claude")
		if len(w.rex.focused) != 0 {
			t.Errorf("the focus went to %q", w.rex.focused)
		}
	})
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.rex.stuck = errors.New("no luck")
		w.writes("Total()", "here")
		w.keys("s")
		w.want("sent 1 comment to claude · its pane could not be focused")
	})
}

func submits(o *Options) { o.Settings.Agent.SubmitAfterSend = true }

// TestSubmit has the agent begin after a send, or tells why it did not. The
// comments are sent either way.
func TestSubmit(t *testing.T) {
	t.Parallel()
	for want, did := range map[string]send.Submitted{
		"sent 1 comment · claude is working":                                                    {State: send.Working},
		"sent 1 comment · claude asks something":                                                {State: send.Blocked},
		"sent 1 comment · claude has taken it":                                                  {State: send.Finished},
		"sent 1 comment to claude · it closed then":                                             {Err: ErrAgentGone},
		"sent 1 comment to claude · answer its prompt first, then press enter there":            {Err: ErrAtPrompt},
		"sent 1 comment to claude · press enter there: its input had text before":               {Err: fmt.Errorf("x: %w", ErrHadText)},
		"sent 1 comment to claude · press enter there: it was not at rest":                      {Err: ErrBusy},
		"sent 1 comment to claude · press enter there: the review is long":                      {Err: ErrLong},
		"sent 1 comment to claude · press enter there: its input could not be read":             {Err: ErrInput},
		"sent 1 comment to claude · press enter there: its input does not show just the review": {Err: ErrNotTaken},
		"sent 1 comment to claude · press enter there: the review is still in its input":        {Err: ErrNotBegun},
		"sent 1 comment to claude · look there whether it began: enter was pressed":             {Err: fmt.Errorf("%w: %w", ErrNotKnown, context.Canceled)},
		"sent 1 comment to claude · look there whether enter was pressed: Rex did not tell":     {Err: ErrPress},
		"sent 1 comment to claude · press enter there":                                          {Err: errors.New("no luck")},
	} {
		in(t, 170, 40, submits, func(w *world) {
			w.files(shop()...)
			w.want("rexiew // send + enter → claude · cart-total")
			w.writes("Total()", "here")
			w.rex.submitted = did
			w.keys("s")
			w.want(want)
			w.wantSent(claude.ID, []string{"here"})
			w.wantTexts()
			w.wantKept()
			if w.rex.enters != 1 || len(w.rex.focused) != 1 {
				t.Errorf("%d times enter, focus %q", w.rex.enters, w.rex.focused)
			}
			w.keys("s")
			w.want("no comments yet")
			if w.rex.enters != 1 {
				t.Error("enter was pressed again")
			}
		})
	}
}

// TestSubmitNot has no enter: it is not asked for, or nothing was pasted.
func TestSubmitNot(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.keys("s")
		w.want("sent 1 comment to claude")
		if w.rex.enters != 0 {
			t.Error("enter was pressed")
		}
	})
	for _, fails := range []error{ErrAtPrompt, &PartlyError{1, 2, errors.New("x")}} {
		in(t, 170, 40, submits, func(w *world) {
			w.files(shop()...)
			w.writes("Total()", "here")
			w.rex.fails = fails
			w.keys("s")
			w.wantTexts("here")
			if w.rex.enters != 0 {
				t.Error("enter was pressed")
			}
		})
	}
}

// TestSubmitPicked asks first when the agent is not known to be here, and says
// that enter follows.
func TestSubmitPicked(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, submits, func(w *world) {
		w.files(shop()...)
		w.agents(elsewhere)
		w.writes("Total()", "here")
		w.rex.submitted = send.Submitted{State: send.Working}
		w.keys("s")
		w.want("send 1 comment to which agent? enter is pressed there")
		if w.rex.enters != 0 {
			t.Fatal("enter was pressed before one was picked")
		}
		w.pass(time.Second)
		w.keys("1")
		w.want("claude is working")
		w.wantSent(elsewhere.ID, []string{"here"})
	})
}

// TestSubmitStops presses no enter once the program is to end.
func TestSubmitStops(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, submits, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.rex.pasting, w.rex.submitting = time.Second, time.Second
		w.keys("s", "q")
		w.pass(5 * time.Second)
		if !w.quit || w.rex.enters != 0 {
			t.Errorf("quit %v, %d times enter", w.quit, w.rex.enters)
		}
		w.wantKept()
	})
	in(t, 170, 40, submits, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.rex.submitting = time.Hour
		w.keys("s")
		w.pass(time.Second)
		if err, cut := w.m.finish(context.Background(), &bytes.Buffer{}); err != nil || cut != nil {
			t.Errorf("finish gave %v, %v", err, cut)
		}
		if w.rex.enters != 0 {
			t.Error("enter was pressed")
		}
		w.wantKept()
	})
}

// TestSavedDuringSend rewrites one of two comments while the agent begins with
// them. What is in the file then tells of the send before the send itself does.
func TestSavedDuringSend(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, submits, func(w *world) {
		s := simulation{world: w, sent: map[string]bool{}, deleted: map[string]bool{}}
		w.guard = s.nothingLost
		w.files(shop()...)
		w.writes("Total()", "here")
		w.writes("SKU ==", "there")
		w.rex.submitting = 20 * time.Second
		w.keys("s")
		w.wantTexts("here", "there")
		w.writes("SKU ==", " as well")
		if !w.m.out.running {
			t.Fatal("the send is over: this tests nothing")
		}
		w.wantTexts("there as well")
		w.pass(time.Minute)
		w.wantKept("there as well")
		if len(s.sent) != 2 || len(s.early) > 0 {
			t.Errorf("%d comments were sent, and %d are gone without", len(s.sent), len(s.early))
		}
	})
}

// TestSendReadsAnew has a file change that the screen does not know of yet.
func TestSendReadsAnew(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Remove(sku string)", "use slices")
		files := shop()
		files[1] = changed("cart/cart.go", oldCart, "// a new line\n"+newCart)
		w.now(files...)
		w.keys("s")
		w.wantSent(claude.ID, []string{"cart/cart.go:39\n"})
	})
}

// TestRefused has every reason not to send told, with nothing lost.
func TestRefused(t *testing.T) {
	t.Parallel()
	partly := func(arrived int, err error) error { return &PartlyError{arrived, 4, err} }
	for name, tt := range map[string]struct {
		change func(*Options)
		do     func(w *world)
		want   string
	}{
		"not in Rex": {change: func(o *Options) { o.Agents, o.NoAgents = nil, errors.New("not in Rex") }, want: "not in Rex, press y to copy"},
		"no agent":   {do: func(w *world) { w.agents() }, want: "no agent in this session, press y to copy"},
		"no answer": {do: func(w *world) { w.rex.tell(errors.New("no luck")); w.settle() },
			want: "cannot ask for the agents: no luck, press y to copy"},
		"at a prompt": {do: func(w *world) { w.agents(atPrompt(claude)) }, want: "answer claude's prompt first, press y to copy"},
		"closed":      {do: func(w *world) { w.rex.fails = ErrAgentGone }, want: "claude closed, press y to copy"},
		"at a prompt by now": {do: func(w *world) { w.rex.fails = fmt.Errorf("x: %w", ErrAtPrompt) },
			want: "answer claude's prompt first, press y to copy"},
		"takes no paste":  {do: func(w *world) { w.rex.fails = ErrTakesNoPaste }, want: "claude takes no paste now, press y to copy"},
		"partly":          {do: func(w *world) { w.rex.fails = partly(2, ErrAtPrompt) }, want: "only 2 of 4 parts reached claude, clear its input"},
		"partly, closed":  {do: func(w *world) { w.rex.fails = partly(2, ErrAgentGone) }, want: "claude closed, press y to copy"},
		"maybe partly":    {do: func(w *world) { w.rex.fails = partly(0, errors.New("x")) }, want: "look at the input of claude before sending again"},
		"nothing of it":   {do: func(w *world) { w.rex.fails = partly(0, ErrAtPrompt) }, want: "answer claude's prompt first, press y to copy"},
		"too large":       {do: func(w *world) { w.rex.fails = send.ErrTooLarge }, want: "the review is over 256 KB, press y to copy"},
		"something else":  {do: func(w *world) { w.rex.fails = errors.New("no luck") }, want: "not sent: no luck, press y to copy"},
		"cannot read now": {do: func(w *world) { w.read.now = failsNow }, want: "not sent: git: no luck, press y to copy"},
		"another sends": {do: func(w *world) {
			unlock, err := w.notes.other.LockSend()
			if err != nil {
				w.t.Fatal(err)
			}
			w.t.Cleanup(unlock)
		}, want: "a send runs"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in(t, 170, 40, tt.change, func(w *world) {
				w.files(shop()...)
				w.writes("Total()", "here")
				if tt.do != nil {
					tt.do(w)
				}
				w.keys("s")
				w.want(tt.want)
				w.wantSent("")
				w.wantTexts("here")
				w.wantKept("here")
				w.keys("esc", "y")
				w.want("copied 1 comment · still unsent")
				if len(w.copied) != 1 || !strings.Contains(w.copied[0], "here") {
					t.Errorf("copied %q", w.copied)
				}
			})
		})
	}
}

func failsNow(context.Context) ([]git.File, error) { return nil, errors.New("git: no luck") }

// TestSendNewerFile does not send what a newer rexiew keeps, as it could not be
// told of it.
func TestSendNewerFile(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		if err := os.WriteFile(w.notes.LogValue().String(), []byte(`{"format": 99}`), 0o600); err != nil {
			t.Fatal(err)
		}
		w.pass(3 * time.Second)
		w.keys("s")
		w.want("restart rexiew to send, press y to copy")
		w.wantSent("")
		w.wantTexts("here")
		w.keys("y")
		w.want("copied 1 comment")
	})
}

// TestSentElsewhere has another rexiew take the comments out right before.
func TestSentElsewhere(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.elsewhere(func(s *comment.Set) { s.Clear() })
		w.keys("s")
		w.want("no comments left")
		w.wantSent("")
		w.pass(time.Minute)
		w.wantTexts()
	})
}

// TestSendCannotSave sends what could not be saved, and not a second time.
func TestSendCannotSave(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.notes.err = errors.New("no room")
		w.keys("s")
		w.want("sent 1 comment to claude, but they are still in the file: no room")
		w.wantTexts()
		w.wantKept("here")
		w.keys("s")
		w.want("no comments yet")
		w.wantSent(claude.ID, []string{"here"})
		w.notes.err = nil
		w.pass(saveRetry)
		w.wantKept()
	})
}

// TestUnsure does not take the only agent it knows for the only one there is.
func TestUnsure(t *testing.T) {
	t.Parallel()
	unsure := errors.New("no luck")
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.rex.err = unsure // the header does not know yet
		w.keys("s")
		w.want("send 1 comment to which agent?", "there can be others", "1  claude")
		w.wantSent("")
	})
	in(t, 170, 40, func(o *Options) { o.Beside = claude.ID }, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.rex.err = unsure
		w.keys("s")
		w.wantSent(claude.ID, []string{"here"}) // the one it was opened beside
	})
}

// TestNeverByItself asks for agents that are not known to work here.
func TestNeverByItself(t *testing.T) {
	t.Parallel()
	for _, a := range []send.Agent{elsewhere, hidden} {
		for _, beside := range []string{"", a.ID} {
			in(t, 170, 40, func(o *Options) { o.Beside = beside }, func(w *world) {
				w.files(shop()...)
				w.agents(a)
				w.writes("Total()", "here")
				w.keys("s")
				w.want("send 1 comment to which agent?")
				w.wantSent("")
			})
		}
	}
}

// TestWriteDuringSend keeps what is written, rewritten and deleted while the
// comments are on their way.
func TestWriteDuringSend(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Remove(sku string)", "first")
		w.writes("Total()", "second")
		w.rex.pasting = pasteLimit / 2
		w.keys("s", "s")
		w.want("a send runs")
		if !w.m.out.running {
			t.Error("the second press ended the first send")
		}
		w.keys("esc")
		w.toLine("Total()")
		w.keys("c")
		w.types(", again")
		w.keys("enter")
		w.toLine("Remove(sku string)")
		w.keys("n", "d", "d")
		w.want("comment deleted")
		w.wantKept("second, again")
		w.writes("sum := 0", "third")
		w.toLine("return false")
		w.keys("c")
		w.types("half")
		w.pass(pasteLimit)
		w.want("sent 2 comments", "half")
		if len(w.rex.focused) != 0 {
			t.Error("the focus left while a comment was written")
		}
		w.wantSent(claude.ID, []string{"first", "second"})
		if s := w.rex.got()[0].text; strings.Contains(s, "again") || strings.Contains(s, "third") {
			t.Errorf("sent:\n%s", s)
		}
		w.wantTexts("second, again", "third")
		w.wantKept("second, again", "third")
		w.keys("enter")
		w.rex.pasting = 0
		w.keys("s")
		w.want("sent 3 comments")
		w.wantTexts()
		w.wantKept()
	})
}

// TestDeleteDuringSend has a comment that was deleted stay so, also when the
// send that had it fails.
func TestDeleteDuringSend(t *testing.T) {
	t.Parallel()
	for _, fails := range []error{nil, ErrAgentGone} {
		in(t, 170, 40, nil, func(w *world) {
			w.files(shop()...)
			w.writes("Total()", "here")
			w.rex.pasting, w.rex.fails = 10*time.Second, fails
			w.keys("s", "k", "n", "d", "d")
			w.want("comment deleted")
			w.wantTexts()
			w.pass(20 * time.Second)
			w.wantTexts()
			w.wantKept()
		})
	}
}

// TestRewriteSent has the comment that is being rewritten sent meanwhile. What
// was typed is there after it.
func TestRewriteSent(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.rex.pasting = 10 * time.Second
		w.keys("s")
		w.toLine("Total()")
		w.keys("c")
		w.types(" more")
		w.pass(20 * time.Second)
		w.wantTexts()
		w.keys("enter")
		w.wantTexts("here more")
		w.wantKept("here more")
	})
}

// TestSlowSend tells of a send that takes time, and lets the user go on.
func TestSlowSend(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.rex.slow, w.rex.pasting = 3*time.Second, 5*time.Second
		w.keys("s")
		w.pass(patience)
		w.want("sending 1 comment…")
		w.keys("f")
		w.want("README.md")
		w.pass(5 * time.Second)
		w.pass(5 * time.Second)
		w.wantSent(claude.ID, []string{"here"})
	})
	in(t, 170, 40, nil, func(w *world) { // rex does not answer at all
		w.files(shop()...)
		w.writes("Total()", "here")
		w.rex.slow = time.Hour
		w.keys("s")
		w.pass(askLimit)
		w.want("cannot ask for the agents: rex did not answer, press y to copy")
		w.wantSent("")
		w.rex.slow, w.rex.pasting = 0, time.Hour
		w.keys("s")
		w.pass(pasteLimit)
		w.want("look at the input of claude before sending again")
		w.wantTexts("here")
	})
}

// TestHeldSend has no key that waited for the changes send anything.
func TestHeldSend(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.elsewhere(func(s *comment.Set) {
			rows := textOf(shop()[1]).Rows
			s.Save(s.Page(uncommitted, commented(shop()[1]), rows).Start(3, 3, nil), "from before")
		})
		w.pass(3 * time.Second)
		w.wantTexts("from before")
		w.keys("s")
		w.want("not sent: the changes are still being read")
		w.keys("j", "s", "S", "1", "y")
		w.files(shop()...)
		w.want("y came too early: press it again")
		w.pass(time.Minute)
		w.wantSent("")
		if len(w.copied) > 0 || w.m.over != nil {
			t.Errorf("copied %q, popup %v", w.copied, w.m.over)
		}
		w.keys("s")
		w.wantSent(claude.ID, []string{"from before"})
	})
	in(t, 170, 40, nil, func(w *world) { // text for a comment, and no key
		w.files(shop()...)
		w.wait = patience / 2
		w.keys("f")
		w.keys("c", "s", "y", "S", "enter")
		w.pass(patience / 2)
		w.wantTexts("syS")
		w.wantSent("")
	})
	in(t, 170, 40, nil, func(w *world) { // the box for the comment comes with the lines
		w.files(shop()...)
		w.writes("Total()", "here")
		w.wait = time.Second
		w.keys("f", "s")
		w.want("the file is still loading")
		w.pass(patience)
		w.want("Loading the file…")
		w.keys("s")
		w.want("the file is still loading")
		w.keys("c", "s", "y")
		w.pass(5 * time.Second)
		w.want("│ sy ")
		w.wantSent("")
		w.keys("esc")
		if len(w.copied) > 0 {
			t.Errorf("copied %q", w.copied)
		}
		w.keys("s")
		w.wantSent(claude.ID, []string{"here"})
	})
}

// TestTapSend presses the hint that sends.
func TestTapSend(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			w.wantNot("s send")
			w.writes("Total()", "here")
			w.keys("k")
			w.clickOn("s send")
			w.want("s tap again to send 1")
			w.pass(askTime)
			w.wantNot("tap again")
			w.clickOn("s send")
			w.keys("j")
			w.wantNot("tap again")
			w.clickOn("s send")
			w.wantSent("")
			w.clickOn("s tap again")
			w.wantSent(claude.ID, []string{"here"})
			w.wantNot("s send")
		})
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			w.agents()
			w.writes("Total()", "here")
			w.keys("k")
			w.wantNot("s send")
			w.clickOn("y copy")
			w.want("copied 1 comment")
		})
	}
}

// TestHeaderTarget has the header follow the agents without a key.
func TestHeaderTarget(t *testing.T) {
	t.Parallel()
	in(t, 124, 40, nil, func(w *world) {
		w.files(shop()...)
		for _, tt := range []struct {
			agents []send.Agent
			want   string
		}{
			{[]send.Agent{claude}, "rexiew // send → claude · cart-total"},
			{nil, "rexiew // send → no agent"},
			{[]send.Agent{claude, codex}, "rexiew // send → pick one of 2"},
			{[]send.Agent{codex, elsewhere}, "rexiew // send → tests · flaky"},
		} {
			w.agents(tt.agents...)
			w.want(tt.want)
		}
		w.rex.tell(errors.New("no luck"), codex)
		w.settle()
		w.wantNot("tests · flaky")
		w.rex.tell(errors.New("no luck"))
		w.settle()
		w.want("send → not known")
		w.send(tea.WindowSizeMsg{Width: 90, Height: 40})
		w.agents(send.Agent{ID: "1", App: "claude", Tab: strings.Repeat("長い", 40), Root: "/shop", RootKnown: true, Folder: "/shop", FolderKnown: true})
		w.want("‹ uncommitted ›", "send → claude · 長い")
		w.send(tea.WindowSizeMsg{Width: 170, Height: 40}) // nothing goes for a name that has no end
		w.want("uncommitted  branch  last turn  commits", "rexiew // send → claude · 長い")
	})
	in(t, 124, 40, func(o *Options) { o.Agents, o.NoAgents = nil, errors.New("not in Rex") }, func(w *world) {
		w.files(shop()...)
		w.wantNot("send →")
	})
}

// TestHeaderWidths has who gets the comments in sight at every width, and the same
// form in all scopes and tabs.
func TestHeaderWidths(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		scoped(w)
		w.agents(claude)
		w.openPR(shopPR())
		w.keys("1")
		type form struct{ folded, brand bool }
		forms := map[int]form{}
		for _, key := range []string{"", "shift+tab", "shift+tab", "2", "3"} {
			if key != "" {
				w.keys(key)
			}
			for width := 170; width >= narrowWidth; width-- {
				w.send(tea.WindowSizeMsg{Width: width, Height: 40})
				head, _, _ := strings.Cut(w.text(), "\n")
				who := "send → claude · cart-total"
				if width < 80 { // the words before the name may be short
					who = "→ claude · cart-total"
				}
				if !strings.HasSuffix(strings.TrimRight(head, " "), who) {
					t.Fatalf("at %d it does not tell who gets the comments:\n%s", width, head)
				}
				is := form{strings.Contains(head, "‹ "), strings.Contains(head, "rexiew // ")}
				if w.m.pr.open {
					is.folded = forms[width].folded // it has no scopes
				}
				if was, ok := forms[width]; ok && was != is {
					t.Fatalf("at %d the form is another one:\n%s", width, head)
				}
				forms[width] = is
			}
		}
		for width, want := range map[int]form{114: {false, true}, 113: {false, false}, 104: {false, false}, 103: {true, false}} {
			if forms[width] != want {
				t.Errorf("at %d the form is %v, want %v", width, forms[width], want)
			}
		}
	})
}

// TestFoldedScopes goes both ways through the scopes with the mouse.
func TestFoldedScopes(t *testing.T) {
	t.Parallel()
	in(t, 90, 40, nil, func(w *world) {
		scoped(w)
		w.agents(claude)
		w.want("‹ uncommitted ›")
		w.clickOn("›")
		w.want("‹ branch vs main ›")
		w.clickOn("›")
		w.want("‹ last turn ›")
		w.clickOn("‹")
		w.want("‹ branch vs main ›")
		w.clickOn("main ›")
		w.want("enter use")
	})
}

// TestQuitDuringSend has q wait for a send, and a second one not.
func TestQuitDuringSend(t *testing.T) {
	t.Parallel()
	for _, focus := range []bool{true, false} {
		in(t, 170, 40, func(o *Options) { o.Settings.Agent.FocusAfterSend = focus }, func(w *world) {
			w.files(shop()...)
			w.writes("Total()", "here")
			w.rex.slow, w.rex.pasting = time.Second, 5*time.Second
			w.keys("s", "q")
			w.want("rexiew quits after it")
			w.pass(3 * time.Second)
			if w.quit {
				t.Fatal("it did not wait")
			}
			w.pass(5 * time.Second)
			if !w.quit || focus != (len(w.rex.focused) == 1) {
				t.Errorf("quit %v, focus %q", w.quit, w.rex.focused)
			}
			w.wantKept()
		})
	}
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.rex.pasting = 5 * time.Second
		w.keys("s", "q", "q")
		if !w.quit {
			t.Error("the second q waits")
		}
	})
	in(t, 170, 40, nil, func(w *world) { // it fails, so there is something to read
		w.files(shop()...)
		w.writes("Total()", "here")
		w.rex.pasting, w.rex.fails = 5*time.Second, ErrAgentGone
		w.keys("s", "q")
		w.pass(time.Minute / 10)
		w.want("claude closed")
		if w.quit {
			t.Error("it quit with the comments not sent")
		}
	})
}

// TestEndDuringSend ends the program in the middle of a send, as a signal does.
func TestEndDuringSend(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		slow, pasting time.Duration
		sent          bool
		kept          []string
		cut           bool
		within        time.Duration
	}{
		"asking":            {slow: time.Hour, kept: []string{"here"}, within: time.Second},
		"pasting":           {pasting: 5 * time.Second, sent: true, within: 6 * time.Second},
		"pasting for hours": {pasting: time.Hour, kept: []string{"here"}, cut: true, within: lastPaste + time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			in(t, 170, 40, nil, func(w *world) {
				w.files(shop()...)
				w.writes("Total()", "here")
				w.rex.slow, w.rex.pasting = tt.slow, tt.pasting
				w.keys("s")
				w.pass(100 * time.Millisecond)
				start := time.Now()
				var out bytes.Buffer
				err, cut := w.m.finish(context.Background(), &out)
				if told := strings.Contains(out.String(), "rexiew: claude is still getting the review"); told != (tt.pasting > 0) {
					t.Errorf("the terminal has %q", out.String())
				}
				if err != nil || (cut != nil) != tt.cut {
					t.Errorf("finish gave %v, %v", err, cut)
				}
				if took := time.Since(start); took > tt.within {
					t.Errorf("the end took %v", took)
				}
				if sent := len(w.rex.got()) == 1; sent != tt.sent {
					t.Errorf("sent %v", sent)
				}
				w.wantKept(tt.kept...)
			})
		})
	}
}

// TestCopy copies what an agent would get, but for how to reply, and keeps the
// comments.
func TestCopy(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.keys("y")
		w.want("no comments yet")
		w.writes("Total()", "here")
		w.keys("y")
		w.want("copied 1 comment · still unsent")
		w.wantKept("here")
		w.pass(time.Minute)
		w.read.now = failsNow // what is on the screen does
		w.keys("y")
		w.want("copied 1 comment · still unsent")
		w.now(shop()...)
		w.keys("s")
		if len(w.copied) != 2 || !strings.Contains(w.copied[0], "here") || strings.Contains(w.copied[0], "rexiew reply") || w.copied[1] != w.copied[0] || !strings.Contains(w.rex.got()[0].text, "rexiew reply") {
			t.Errorf("copied %q and sent %q", w.copied, w.rex.got())
		}
	})
}

// TestStatusUnsent tells the terminal of the comments.
func TestStatusUnsent(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		status := func(want string) {
			t.Helper()
			if s := w.m.View().ProgramStatus; s.Message != want {
				t.Errorf("the status is %q, want %q", s.Message, want)
			}
		}
		w.files(shop()...)
		status("reviewing 4 files")
		w.writes("Total()", "here")
		status("1 unsent comment")
		w.writes("Remove(sku string)", "there")
		status("2 unsent comments")
		w.keys("s")
		status("reviewing 4 files")
	})
}

// TestSendWithoutChanges sends comments on what is not among the changes any
// more.
func TestSendWithoutChanges(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.tree.files["cart/cart.go"] = newCart
		w.files(shop()...)
		w.writes("Total()", "here")
		w.files([]changes.File{}...)
		w.want("s send to agent")
		w.keys("s")
		w.wantSent(claude.ID, []string{"cart/cart.go:25", "here"})
	})
}

// TestSplitPane is a pane beside another on a laptop. It has the wide form, and
// all of the name of who gets the comments.
func TestSplitPane(t *testing.T) {
	t.Parallel()
	for submit, want := range map[bool]string{false: " → claude · cart-total", true: "›  enter → claude · cart-total"} {
		in(t, 74, 38, func(o *Options) { o.Settings.Agent.SubmitAfterSend = submit }, func(w *world) {
			scoped(w)
			w.agents(claude)
			if !w.m.hasList() {
				t.Error("the list has no pane")
			}
			if n := w.m.layout().list.w; n != autoLeast {
				t.Errorf("the list has %d columns, want %d", n, autoLeast)
			}
			w.want(want)
			if submit {
				return
			}
			w.clickOn("›")
			w.want("‹ branch vs main ›", " → claude · cart-total")
		})
	}
}
