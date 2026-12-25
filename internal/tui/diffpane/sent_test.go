package diffpane

import (
	"fmt"
	"testing"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/panetest"
)

// answered is a cart with comments that were sent, one of them on the line of
// one that was not.
func answered(t testing.TB) Content {
	c := cart(t)
	sent := func(id, from, to, body string, s Sent) Comment {
		m := on(t, c, id, from, to, body)
		s.At, s.First = text.Const("14:20"), text.Clean(body).Line()
		m.Sent = &s
		return m
	}
	return withComments(c,
		on(t, c, "a", "\t\tsum += it.Price", "\t\tsum += it.Price * it.Qty", "Qty can be 0 here."),
		sent("b", "\t\tsum += it.Price", "\t\tsum += it.Price * it.Qty", "Should this skip free items?",
			Sent{Change: text.Const("lines changed"), Weight: Strong, Was: "> sum += it.Price\n"}),
		sent("c", "it.SKU == sku", "it.SKU == sku", "Compare them without case.", Sent{Change: text.Const("changed nearby"), Weight: Noted}),
		sent("d", "return false", "return false", "What does the caller do with it?", Sent{}))
}

// TestSentScreens compares panes with comments that were sent with those in
// testdata.
func TestSentScreens(t *testing.T) {
	for name, do := range map[string]func(*Pane){
		"sent":      func(p *Pane) { p.ToComment("c") },
		"sent-open": func(p *Pane) { p.ToComment("c"); p.Toggle(); p.ToComment("b"); p.Toggle() },
	} {
		for _, w := range []int{122, 50} {
			t.Run(fmt.Sprintf("%s-%d", name, w), func(t *testing.T) {
				p := show(t, answered(t), settings(), w, 44)
				do(p)
				panetest.Golden(t, framed(t, p))
			})
		}
	}
}

func TestSentKeys(t *testing.T) {
	p := show(t, answered(t), settings(), 122, 44)
	for _, want := range []string{"box a", "box b", "box c", "box d"} {
		p.NextComment()
		wantAt(t, p, "a step", want)
	}
	if id, ok := p.OnSent(); id != "d" || !ok || !p.Folds() {
		t.Errorf("on %q, %v", id, ok)
	}
	if id, ok := p.Here(); ok {
		t.Errorf("%q can be changed", id)
	}
	if id, _ := p.AskDelete(text.Const("d")); id != "" || p.AsksDelete() {
		t.Errorf("%q can be deleted", id)
	}
	p.Toggle()
	if p.Folds() {
		t.Error("it is still folded")
	}
	// It stays open while other comments change, and has the cursor.
	p.SetComments(p.content.Comments[1:])
	if p.Folds() {
		t.Error("it is folded again")
	}
	wantAt(t, p, "a change", "box d")

	// On the line itself the one that was not sent is the one to change.
	p.SetComments(answered(t).Comments)
	p.ToComment("a")
	p.Down(-1)
	if id, ok := p.Here(); id != "a" || !ok {
		t.Errorf("here is %q", id)
	}
	p.SetComments(p.content.Comments[1:])
	if id, ok := p.Here(); ok {
		t.Errorf("here is %q", id)
	}
}

func TestSentMouse(t *testing.T) {
	p := show(t, answered(t), settings(), 122, 44)
	press := func(target any) Pressed { return p.Press(draw.Hit{Target: target}, false) }
	if got := press(boxTarget{id: "c"}); got != OnBox || !p.Folds() {
		t.Errorf("the first press gave %v", got)
	}
	if got := press(boxTarget{id: "c"}); got != OnBox || p.Folds() {
		t.Errorf("the second press gave %v", got)
	}
	if got := press(buttonTarget{dismissButton, "c"}); got != Dismisses {
		t.Errorf("the button gave %v", got)
	}
}

// TestSentColors has the color of comments kept for those still to be sent, also
// for the lines they are on.
func TestSentColors(t *testing.T) {
	c := answered(t)
	c.Comments = c.Comments[1:]
	p := show(t, c, settings(), 122, 44)
	for _, id := range []string{"b", "c"} {
		p.ToComment(id)
		p.Toggle()
		for i, l := range p.View().Lines {
			for _, r := range l.Runs() {
				if r.Ink == p.theme.Range || r.Ink == p.theme.RangeSaved || r.Ink == p.theme.Plain.Comment {
					t.Errorf("line %d has %q in the color of a comment", i, r.Text)
				}
			}
		}
	}
}
