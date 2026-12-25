package diffpane

import (
	"fmt"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/panetest"
)

// replied is answered with replies to b, which has two, and to d, whose lines
// nothing is known of.
func replied(t testing.TB) Content {
	c := answered(t)
	for i := range c.Comments {
		m := &c.Comments[i]
		switch m.ID {
		case "b":
			m.Sent.Replies = []Reply{
				{At: text.Const("14:23"), Text: "Free items stay in, as the count needs them.\n\n> Should this skip\nNo."},
				{At: text.Const("14:31"), Text: "I was wrong: 無料の品物は数えない。 They are skipped now."},
			}
		case "d":
			m.Sent.Replies = []Reply{{At: text.Const("14:24"), Text: "It tells the user."}}
		}
	}
	return c
}

func TestReplyScreens(t *testing.T) {
	for name, do := range map[string]func(*Pane){
		"reply":      func(p *Pane) { p.ToComment("d") },
		"reply-open": func(p *Pane) { p.ToComment("b"); p.Toggle() },
	} {
		for _, w := range []int{122, 50} {
			t.Run(fmt.Sprintf("%s-%d", name, w), func(t *testing.T) {
				p := show(t, replied(t), settings(), w, 44)
				do(p)
				panetest.Golden(t, framed(t, p))
			})
		}
	}
}

// TestReplyArrives keeps what one reads where it is, and what is open open.
func TestReplyArrives(t *testing.T) {
	c := replied(t)
	p := show(t, answered(t), settings(), 122, 20)
	p.ToComment("d")
	before := framed(t, p)
	p.SetComments(c.Comments)
	wantAt(t, p, "a reply", "box d")
	after := framed(t, p)
	if !strings.Contains(after, "replied") || strings.Contains(before, "replied") {
		t.Errorf("the reply is not told of:\n%s", after)
	}
	p.SetComments(answered(t).Comments)
	p.ToComment("b")
	p.Toggle()
	p.ToComment("c")
	row := func() int {
		for y, l := range strings.Split(framed(t, p), "\n") {
			if strings.Contains(l, "Compare them") {
				return y
			}
		}
		return -1
	}
	at := row()
	p.SetComments(c.Comments) // which makes the box above higher
	wantAt(t, p, "a reply above", "box c")
	if got := row(); got != at || at < 0 {
		t.Errorf("the comment went from row %d to %d", at, got)
	}
	p.ToComment("b")
	if p.Folds() {
		t.Error("it is folded again")
	}
}

// TestLongReply goes through a reply that is higher than the pane.
func TestLongReply(t *testing.T) {
	c := answered(t)
	var b strings.Builder
	for n := range 60 {
		fmt.Fprintf(&b, "line %d.\n", n)
	}
	c.Comments[2].Sent.Replies = []Reply{{At: text.Const("14:23"), Text: b.String()}}
	p := show(t, c, settings(), 122, 20)
	p.ToComment("c")
	p.Toggle()
	seen := map[int]bool{}
	for range 12 {
		s := framed(t, p)
		for n := range 60 {
			if strings.Contains(s, fmt.Sprintf(" line %d. ", n)) {
				seen[n] = true
			}
		}
		if p.on != "c" {
			break
		}
		p.HalfPage(1)
	}
	if len(seen) != 60 || p.on == "c" {
		t.Errorf("%d of 60 lines were seen, and the cursor is on %q", len(seen), p.on)
	}
}

// TestHostileReply draws nothing of a reply as it is that a terminal would act on.
func TestHostileReply(t *testing.T) {
	c := answered(t)
	c.Comments[2].Sent.Replies = []Reply{{At: text.Const("14:23"), Text: "a\x1b[31mb\x07c\u202ed\r\ne\tf"}}
	p := show(t, c, settings(), 122, 44)
	p.ToComment("c")
	p.Toggle()
	s := framed(t, p)
	if strings.ContainsAny(s, "\x1b\x07\u202e\r\t") || !strings.Contains(s, "a[31mbcd") || !strings.Contains(s, "e    f") {
		t.Errorf("got\n%s", s)
	}
}
