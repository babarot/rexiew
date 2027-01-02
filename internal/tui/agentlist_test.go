package tui

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/send"
)

// TestAgentList has the list at every width, with all there is to tell of an
// agent.
func TestAgentList(t *testing.T) {
	t.Parallel()
	named := send.Agent{ID: "block:9", Label: "review bot", App: "claude", Tab: "Window 58934eac", State: "idle", Folder: "/shop/x", FolderKnown: true, Root: "/shop", RootKnown: true}
	for _, width := range widths {
		in(t, width, 34, func(o *Options) { o.Beside = codex.ID }, func(w *world) {
			w.files(shop()...)
			w.agents(claude, atPrompt(codex), named, hidden, elsewhere)
			w.writes("Total()", "here")
			w.keys("S", "1") // it was on its way when the list came
			w.wantSent("")
			w.pass(lookFirst)
			w.want("opened beside", "at a prompt", "folder unknown")
			w.keys("1")
			w.wantSent(claude.ID, []string{"here"})
			w.writes("Total()", "again")
			w.keys("S")
			w.want("last used")
			golden(t, fmt.Sprintf("agents-%d", width), w.text())
			w.keys("esc")
			w.agents(elsewhere, hidden)
			w.keys("S")
			w.want("No agent works in this repository.")
			golden(t, fmt.Sprintf("agents-elsewhere-%d", width), w.text())
		})
	}
}

// TestPickByKey picks with the arrows, and is told of a prompt.
func TestPickByKey(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.agents(claude, codex)
		w.writes("Total()", "here")
		w.keys("s") // two work here
		w.want("send 1 comment to which agent?", "1-2 pick", "enter send")
		w.pass(lookFirst)
		w.keys("down", "down", "up", "9", "down")
		w.want("▎2  tests")
		w.rex.set(func() { w.rex.agents[1] = atPrompt(codex) })
		w.keys("enter")
		w.want("answer tests's prompt first, press y to copy")
		w.wantSent("")
		w.agents(claude, codex)
		w.keys("S")
		w.pass(lookFirst)
		w.keys("2")
		w.wantSent(codex.ID, []string{"here"})
		w.keys("S")
		w.want("no comments yet")
	})
}

// TestTypedOn has the user go on after s, while rex still has to answer. No list
// comes over that, and nothing of what is typed sends.
func TestTypedOn(t *testing.T) {
	t.Parallel()
	for name, on := range map[string]func(w *world){
		"a key":     func(w *world) { w.keys("j") },
		"s again":   func(w *world) { w.keys("s") },
		"a click":   func(w *world) { w.clickOn("func (c *Cart) Total") },
		"a paste":   func(w *world) { w.send(tea.PasteMsg{Content: "x"}) },
		"a comment": func(w *world) { w.keys("k", "c", "x", "esc") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in(t, 170, 40, nil, func(w *world) {
				w.files(shop()...)
				w.agents(elsewhere, hidden)
				w.writes("Total()", "here")
				w.rex.slow = 300 * time.Millisecond
				w.keys("s")
				w.pass(100 * time.Millisecond)
				on(w)
				w.pass(messageTime)
				w.want("not sent: press S to pick an agent")
				w.wantNot("which agent?")
				w.keys("k", "c", "2", "enter")
				w.wantSent("")
				if got := strings.Join(texts(w.m.set), " "); !strings.Contains(got, "2") {
					t.Errorf("what was typed is not in the comments %q", got)
				}
			})
		})
	}
}

// TestTypedIntoList types on when the list came before the first key.
func TestTypedIntoList(t *testing.T) {
	t.Parallel()
	for _, open := range []string{"s", "S"} {
		in(t, 170, 40, nil, func(w *world) {
			w.files(shop()...)
			w.agents(elsewhere, hidden)
			w.writes("Total()", "here")
			w.rex.slow = 300 * time.Millisecond
			w.keys(open)
			if open == "S" {
				w.keys("j", "c") // while it still looks for them
			}
			w.pass(300 * time.Millisecond)
			w.want("1  claude")
			w.pass(lookFirst)
			for _, k := range []string{"c", "u", "space", "2", "space", "s", "1", "enter"} {
				w.keys(k)
				w.pass(150 * time.Millisecond)
			}
			w.pass(10 * time.Second)
			w.keys("j", "enter") // whoever thinks for a while still writes
			w.want("which agent?", "not sent: press S to pick an agent")
			w.keys("S")
			w.pass(lookFirst)
			w.keys("s") // a key of the map that the list has no use for
			w.pass(lookFirst)
			w.keys("1")
			w.wantSent("")
			w.keys("S")
			w.send(tea.PasteMsg{Content: "x"})
			w.pass(lookFirst)
			w.keys("1")
			w.wantSent("")
			w.keys("S", "2")
			w.wantSent(elsewhere.ID, []string{"here"})
		})
	}
}

// TestPickAtOnce picks before the list can have been read, which is told, and
// done when asked again.
func TestPickAtOnce(t *testing.T) {
	t.Parallel()
	for name, pick := range map[string]func(w *world){
		"a key":   func(w *world) { w.keys("2") },
		"a press": func(w *world) { w.clickOn("2  tests") },
	} {
		in(t, 170, 40, nil, func(w *world) {
			w.files(shop()...)
			w.agents(claude, codex)
			w.writes("Total()", "here")
			w.keys("S")
			if name == "a press" {
				pick(w) // the first of two
			}
			pick(w)
			w.want("which agent?", "press again to send to tests")
			w.wantSent("")
			w.pass(lookFirst / 2)
			pick(w)
			w.pass(lookFirst / 2)
			pick(w)
			w.wantSent(codex.ID, []string{"here"})
		})
	}
}

// TestPickByMouse presses a row twice, and elsewhere.
func TestPickByMouse(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 40, nil, func(w *world) {
			w.files(shop()...)
			w.agents(claude, codex)
			w.writes("Total()", "here")
			if width == 50 {
				w.keys("S")
			} else {
				w.clickOn("pick one of 2")
			}
			w.clickOn("2  tests")
			w.want("tests  tap again to send")
			w.pass(askTime)
			w.wantNot("tap again")
			w.clickOn("2  tests")
			w.clickOn("1  claude")
			w.want("claude  tap again to send")
			w.click(0, 0)
			w.wantNot("which agent?")
			w.wantSent("")
			w.keys("S")
			w.clickOn("2  tests")
			w.clickOn("2  tests") // too soon after the list came
			w.want("press again to send to tests")
			w.wantSent("")
			w.pass(lookFirst)
			w.clickOn("2  tests")
			w.wantSent(codex.ID, []string{"here"})
		})
	}
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.agents(claude, codex)
		w.writes("Total()", "here")
		w.keys("S")
		w.clickOn("enter send")
		w.want("enter tap again to send")
		w.wantSent("")
		w.pass(lookFirst)
		w.clickOn("enter tap again")
		w.wantSent(claude.ID, []string{"here"})
	})
}

// TestHeaderWhileWriting saves what is written before the list comes.
func TestHeaderWhileWriting(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.toLine("Total()")
		w.keys("c")
		w.types("sS")
		w.clickOn("send →")
		w.want("send 1 comment to which agent?")
		w.wantTexts("sS")
	})
}

// TestListOpensSlowly shows the list before the answer, and drops the answer
// when it is closed.
func TestListOpensSlowly(t *testing.T) {
	t.Parallel()
	in(t, 170, 40, nil, func(w *world) {
		w.files(shop()...)
		w.writes("Total()", "here")
		w.rex.slow = 2 * time.Second
		w.keys("S")
		w.want("looking for the agents…")
		w.keys("enter", "1")
		w.pass(time.Second)
		w.keys("esc")
		w.pass(5 * time.Second)
		w.wantNot("which agent?")
		w.keys("S")
		w.pass(2 * time.Second)
		w.want("1  claude")
		w.keys("esc")
		w.rex.tell(errors.New("no luck"))
		w.keys("S")
		w.pass(2 * time.Second)
		w.want("cannot ask for the agents: no luck")
		w.wantSent("")

		// The list does not come over what was opened meanwhile.
		w.agents(claude, codex)
		w.keys("s", "?")
		w.pass(3 * time.Second)
		w.want("▾ the diff pane", "not sent: press S to pick an agent")
	})
}

// TestManyAgents scrolls.
func TestManyAgents(t *testing.T) {
	t.Parallel()
	in(t, 124, 14, nil, func(w *world) {
		w.files(shop()...)
		var many []send.Agent
		for i := range 30 {
			a := claude
			a.ID, a.Tab = fmt.Sprint(i), fmt.Sprintf("tab %d.", i)
			many = append(many, a)
		}
		w.agents(many...)
		w.writes("Total()", "here")
		w.keys("s")
		w.want("tab 0.", " more")
		x, y := w.at("tab 1.")
		w.send(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown}) // it ran on from the diff
		w.want("▎1  claude")
		w.pass(lookFirst)
		w.keys(strings.Split(strings.Repeat("j", 40), "")...)
		w.want("tab 29.")
		w.wantNot("tab 0.", " more")
		// The wheel goes through them too, and a press that waits for its second
		// one was for the agent from before.
		w.clickOn("enter send")
		w.want("tap again to send")
		w.send(tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelUp})
		w.wantNot("tap again to send")
		w.keys("enter")
		w.wantSent("28", []string{"here"})
	})
}

// TestSentRecord looks at what was sent, and copies it again.
func TestSentRecord(t *testing.T) {
	t.Parallel()
	for _, width := range widths {
		in(t, width, 34, nil, func(w *world) {
			w.files(shop()...)
			w.writes("Remove(sku string)", "first\nmore")
			w.writes("Total()", "second")
			w.keys("s")
			w.pass(time.Hour)
			w.keys("C")
			w.want("Comments (0) · sent 2", "sent  for 30 days, or until you dismiss them", "→ claude · cart-total  2 comments", "cart.go:38", "no change", "first")
			w.wantNot("s send")
			w.keys("enter")
			w.want("choose one of its comments")
			w.keys("d")
			w.want("choose one of its comments", "sent 2")
			w.keys("j", "e")
			w.want("sent: it cannot be changed")
			w.keys("s")
			w.want("no comments yet")
			w.keys("esc")

			w.writes("Total()", "third")
			w.keys("s")
			w.pass(time.Hour)
			w.writes("sum := 0", "fourth")
			w.keys("C")
			w.want("Comments (1) · sent 3")
			golden(t, fmt.Sprintf("sent-%d", width), w.text())
			w.keys("j", "j", "j")
			w.want("y copy again")
			w.keys("y")
			w.want("copied the review sent at ", " again", "Comments (1)")
			if len(w.copied) != 1 || w.copied[0] != withoutReply(w.rex.got()[0].text) {
				t.Errorf("copied %q", w.copied)
			}
			w.clickOn("cart.go:38")
			w.keys("k", "k", "k", "k", "y")
			if len(w.copied) != 2 || w.copied[1] != withoutReply(w.rex.got()[1].text) {
				t.Errorf("copied %q", w.copied)
			}
			w.keys("esc", "C")
			w.clickOn("s send 1")
			w.want("tap again to send 1")
			w.clickOn("s tap again")
			w.wantSent(claude.ID, []string{"first"}, []string{"third"}, []string{"fourth"})
			w.keys("C", "y")
			w.want("copied the review sent at")
		})
	}
}

var (
	howToReply = regexp.MustCompile(`(?s)When you are done with a comment, .*?\n\n(Worktree: )`)
	replyID    = regexp.MustCompile(`(?m)^ *Reply ID: [A-Z2-7]{8}\.\d+\n`)
)

// withoutReply is what the agent got as another one is to get it, which cannot
// reply.
func withoutReply(sent string) string {
	return replyID.ReplaceAllString(howToReply.ReplaceAllString(sent, "$1"), "")
}
