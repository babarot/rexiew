package prpane

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
)

// inverted is what looks chosen on the screen.
func inverted(p *Pane) string {
	var b strings.Builder
	for _, l := range p.BodyView().Lines {
		for _, r := range l.Runs() {
			if r.Inverted {
				b.WriteString(r.Text.String())
			}
		}
	}
	return b.String()
}

// cell is the place of s on the screen.
func cell(t *testing.T, p *Pane, s string) (x, y int) {
	t.Helper()
	y = rowOf(t, p, s)
	before, _, _ := strings.Cut(strings.Split(shown(p.BodyView()), "\n")[y], s)
	return ansi.StringWidth(before), y
}

func pressAt(t *testing.T, p *Pane, s string) Did {
	t.Helper()
	x, y := cell(t, p, s)
	return p.PressBody(p.BodyView().Places.At(x, y))
}

func withCode() *forge.PR {
	pr := many()
	pr.Threads[0].Code = []forge.Code{{Mark: '+', Text: text.Code("sum += price")}}
	pr.Threads[0].Comments[0].Body = says("See [this](https://example.com/a) and 日本語 here.")
	return pr
}

// TestDragInBox copies what is said in boxes, and none of their edges.
func TestDragInBox(t *testing.T) {
	p := pane(t, withCode(), 80, 200)
	pressAt(t, p, "sum +=")
	chosen(t, p, "a.go:1-9")
	x, y := cell(t, p, "An answer")
	p.Drag(x+len("An answe"), y)
	if got := inverted(p); strings.ContainsAny(got, "│├┤") || !strings.HasPrefix(got, "sum += price") || !strings.HasSuffix(got, "An answer") {
		t.Errorf("%q looks chosen", got)
	}
	if got, lost := p.Picked(); lost || got != "sum += price\n\nren · 1h\nSee this (https://example.com/a) and 日本語 here.\nren · 1h\nAn answer" {
		t.Errorf("copied is %q, lost %v", got, lost)
	}

	// Within one row, to the letter, of an item that is chosen and one that is not.
	for _, item := range []int{0, p.ready.find("a.go:1-9")} {
		pressAt(t, p, "日本")
		p.chosen = item
		x, y = cell(t, p, "語")
		p.Drag(x+1, y)
		if got := inverted(p); got != "日本語" {
			t.Errorf("%q looks chosen", got)
		}
		if got, _ := p.Picked(); got != "日本語" {
			t.Errorf("copied is %q", got)
		}
	}

	// From one box to the next, with the file that is on its edge, and over the
	// name of a check.
	pressAt(t, p, "An answer")
	x, y = cell(t, p, "a.go:1-8")
	p.Drag(x+len("a.go:1-"), y)
	if got, _ := p.Picked(); got != "An answer.\n\na.go:1-8" {
		t.Errorf("copied is %q", got)
	}
	for _, item := range []int{0, 1} {
		pressAt(t, p, "What it does")
		p.chosen = item
		_, y = cell(t, p, "bad")
		p.Drag(60, y)
		if got := inverted(p); !strings.HasSuffix(got, "bad") || strings.Contains(got, "✗") {
			t.Errorf("%q looks chosen", got)
		}
		if got, _ := p.Picked(); !strings.HasSuffix(got, "\nbad") || strings.Contains(got, "Checks") {
			t.Errorf("copied is %q", got)
		}
	}
}

// TestClicks tells a click from the start of a drag: the first chooses, one on what
// is chosen shows the rest of it when it is let go, and two at one place are told.
func TestClicks(t *testing.T) {
	p := pane(t, many(), 80, 200)
	if did := pressAt(t, p, "word 1"); did != Nothing {
		t.Errorf("the first press did %v", did)
	}
	p.Picked()
	chosen(t, p, "a.go:1-8")
	want(t, shown(p.BodyView()), "more lines")

	// A drag from there only copies.
	if did := pressAt(t, p, "word 1"); did != Again {
		t.Errorf("the second press did %v", did)
	}
	x, y := cell(t, p, "word 2")
	p.Drag(x+5, y)
	if got, _ := p.Picked(); got != "word 1\n\nword 2" {
		t.Errorf("copied is %q", got)
	}
	want(t, shown(p.BodyView()), "more lines")

	// It is another place, so the second of two is no double click.
	if did := pressAt(t, p, "word 2"); did != Nothing {
		t.Errorf("a press elsewhere in it did %v", did)
	}
	want(t, shown(p.BodyView()), "more lines")
	y = rowOf(t, p, "word 2")
	p.Picked()
	want(t, shown(p.BodyView()), "word 19", "show less")
	if now := rowOf(t, p, "word 2"); now != y {
		t.Errorf("the row went from %d to %d", y, now)
	}

	// A press that is dropped on the way is no click.
	pressAt(t, p, "show less")
	pressAt(t, p, "word 2")
	p.Unpick()
	p.Picked()
	want(t, shown(p.BodyView()), "more lines")

	// A link is told, and shows nothing more.
	p = pane(t, withCode(), 80, 200)
	pressAt(t, p, "An answer")
	x, y = cell(t, p, "this")
	h := p.BodyView().Places.At(x, y)
	if did := p.PressBody(h); did != Nothing || Linked(h) != "https://example.com/a" {
		t.Errorf("a link did %v, to %q", did, Linked(h))
	}
}

// TestWidest has the text no wider than can be read, and only the headings over the
// whole pane. A press beside it does nothing but choose.
func TestWidest(t *testing.T) {
	p := pane(t, many(), 171, 200)
	for l := range strings.Lines(shown(p.BodyView())) {
		if w := ansi.StringWidth(strings.TrimRight(l, "\n")); w > widest && !strings.Contains(l, "▾") {
			t.Errorf("%d cells: %q", w, l)
		}
	}
	y := rowOf(t, p, "✗ bad")
	v := p.BodyView()
	if did := p.PressBody(v.Places.At(widest-1, y)); did != Browses {
		t.Errorf("the end of the row of a check does %v", did)
	}
	if did := p.PressBody(v.Places.At(widest, y)); did != Nothing {
		t.Errorf("what is beside it does %v", did)
	}
}

// TestPlaceAcrossWidths goes from width to width, as when the gap is dragged, and to
// a narrow screen, without the text creeping away.
func TestPlaceAcrossWidths(t *testing.T) {
	var body strings.Builder
	for n := range 60 {
		body.WriteString("This is sentence number ")
		body.WriteString(strings.Repeat("very ", n%7) + text.Int(n).String() + " of it. ")
		if n%20 == 19 {
			body.WriteString("\n\n")
		}
	}
	pr := many()
	pr.Threads[0].Comments[0].Body = says(body.String())
	p := pane(t, pr, 100, 12)
	p.toItem(p.ready.find("a.go:1-9"))
	p.Open(true)
	for range 40 {
		if strings.Contains(strings.SplitN(shown(p.BodyView()), "\n", 2)[0], " 33 of it") {
			break
		}
		p.Body().Down(1)
	}
	top := func() string { return strings.SplitN(shown(p.BodyView()), "\n", 3)[0] }
	first := shown(p.BodyView())
	if !strings.Contains(first, " 33 of it") {
		t.Fatalf("it is not in sight:\n%s", first)
	}
	near := func(what string) {
		t.Helper()
		if s := shown(p.BodyView()); !strings.Contains(s, "33 ") && !strings.Contains(s, "34 ") {
			t.Fatalf("%s the text is at %q:\n%s", what, top(), s)
		}
	}
	for w := 99; w > 40; w-- {
		p.SetBodySize(w, 12, w < 72)
		near("on the way")
	}
	for w := 41; w <= 100; w++ {
		p.SetBodySize(w, 12, w < 72)
		p.BodyView()
	}
	if got := shown(p.BodyView()); got != first {
		t.Errorf("back at the same width it is\n%s\nand was\n%s", got, first)
	}
	// Once it was scrolled there, that is the place.
	p.SetBodySize(50, 12, true)
	p.BodyView()
	p.Body().Down(9)
	here := shown(p.BodyView())
	p.SetBodySize(100, 12, false)
	p.BodyView()
	p.SetBodySize(50, 12, true)
	if got := shown(p.BodyView()); got != here {
		t.Errorf("after a wide screen it is\n%s\nand was\n%s", got, here)
	}
}

// TestPlaceStaysOnTheFirstScreen chooses something in sight without scrolling, and
// has the text made anew.
func TestPlaceStaysOnTheFirstScreen(t *testing.T) {
	p := pane(t, many(), 80, 20)
	pressAt(t, p, "nine")
	p.Unpick()
	before := shown(p.BodyView())
	p.SetQuoted(map[string]bool{"other": true})
	if got := shown(p.BodyView()); got != before {
		t.Errorf("the text moved to\n%s", got)
	}
	chosen(t, p, "a.go:1-9")

	// At the end more is added below, and what is in sight stays.
	p.Body().Down(1000)
	p.SetBodySize(80, 16, false)
	p.Body().Down(1000)
	end := shown(p.BodyView())
	next := many()
	next.Comments = []forge.Comment{by("aoi", "Later.", "z")}
	next.Comments[0].Created = noon.AddDate(-1, 0, 0)
	p.Set(ready(t, next, p.ready))
	above, _, _ := strings.Cut(noBar(end), " ▸ 1 resolved")
	if got := shown(p.BodyView()); !strings.HasPrefix(noBar(got), above) {
		t.Errorf("the text moved from\n%s\nto\n%s", end, got)
	}
}

// TestNothing has each key and press do nothing without a pull request, also when
// there was one.
func TestNothing(t *testing.T) {
	p := pane(t, many(), 80, 20)
	p.BodyView() // the description is chosen, which can be unfolded
	p.Set(nil)
	if has, _ := p.Folds(); has || p.Open(true) || p.Open(false) || p.Step(1, false) || p.Quote() != "" {
		t.Error("something is done")
	}
	p.Body().Down(3)
	p.ScrollInfo(3)
	p.SetBodySize(50, 9, true)
	p.SetBodySize(90, 12, false)
	p.List().Down(1)
	p.Enter()
	p.BodyView()
}

// TestChosenStaysInSight has the rows above a chosen comment take more room, and
// the pane fewer rows.
func TestChosenStaysInSight(t *testing.T) {
	pr := many()
	pr.Body = says(strings.Repeat("many words ", 40))
	begins := func(p *Pane) bool { return strings.Contains(shown(p.BodyView()), "╭ a.go:1-9") }
	p := pane(t, pr, 100, 22)
	pressAt(t, p, "nine")
	p.Unpick()
	p.SetBodySize(50, 22, true)
	if chosen(t, p, "a.go:1-9"); !begins(p) {
		t.Errorf("in a narrow pane it is not to be seen:\n%s", shown(p.BodyView()))
	}
	p = pane(t, pr, 100, 22)
	pressAt(t, p, "nine")
	p.Unpick()
	p.SetBodySize(100, 6, false)
	if chosen(t, p, "a.go:1-9"); !begins(p) {
		t.Errorf("in a low pane it is not to be seen:\n%s", shown(p.BodyView()))
	}
}

// TestUnfoldedIsNotCut unfolds a part that makes its message a long one.
func TestUnfoldedIsNotCut(t *testing.T) {
	pr := many()
	pr.Body = says("One\n\n<details><summary>More</summary>\n\n" + strings.Repeat("row\n\n", 9) + "the last\n\n</details>\n")
	p := pane(t, pr, 80, 200)
	pressAt(t, p, "▸ More")
	want(t, shown(p.BodyView()), "▾ More", "the last")
}
