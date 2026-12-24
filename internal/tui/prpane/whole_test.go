package prpane

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/panetest"
)

func narrow(t *testing.T, pr *forge.PR, w, h int) *Pane {
	t.Helper()
	p := pane(t, pr, w, h)
	p.SetListSize(40, h)
	p.SetBodySize(w, h, true)
	return p
}

// tap presses the first place of s on the screen, and gives its row.
func tap(t *testing.T, p *Pane, s string) (Did, int) {
	t.Helper()
	v := p.BodyView()
	for y, l := range strings.Split(shown(v), "\n") {
		if before, _, ok := strings.Cut(l, s); ok {
			return p.PressBody(v.Places.At(len([]rune(before)), y)), y
		}
	}
	t.Fatalf("no %q in:\n%s", s, shown(v))
	return Nothing, 0
}

func rowOf(t *testing.T, p *Pane, s string) int {
	t.Helper()
	for y, l := range strings.Split(shown(p.BodyView()), "\n") {
		if strings.Contains(l, s) {
			return y
		}
	}
	t.Fatalf("no %q in:\n%s", s, shown(p.BodyView()))
	return 0
}

func chosen(t *testing.T, p *Pane, name string) {
	t.Helper()
	if got := nameOf(p); got != name {
		t.Errorf("%s is chosen, want %s", got, name)
	}
}

// many is a pull request with something of every kind, taller than the screens
// here.
func many() *forge.PR {
	done := threadOf(5, "It is done.")
	done.Resolved = true
	return &forge.PR{Number: 1, Title: text.Const("A title"), Body: says("What it does.\n\n<details><summary>More</summary>\n\nInside.\n\n</details>"),
		Checks: []forge.Check{{Name: text.Const("bad"), Result: forge.Failed, URL: forge.ParseLink("https://x.test/c")}, {Name: text.Const("good"), Result: forge.Passed}},
		Tally:  forge.Tally{Failed: 1, Passed: 1},
		Threads: []forge.Thread{threadOf(9, "nine", "An answer."), threadOf(8, strings.ReplaceAll(numbered(20), "\n", "\n\n"), "An end."),
			threadOf(7, "seven"), threadOf(6, "six"), done}}
}

func TestWhole(t *testing.T) {
	p := narrow(t, many(), 50, 200)
	all := shown(p.BodyView())
	last := -1
	for _, s := range []string{"A title", "▾ Description", "│ What it does.", "▾ Checks (2)", "✗ bad", "▸ 1 passed", "▾ Comments (5)", "╭ a.go:1-9 ─", "│   nine", "├──", "│   An answer.", "╭ a.go:1-8 ─", "… 34 more lines", "│   An end.", "│   six", "▸ 1 resolved"} {
		at := strings.Index(all, s)
		if at <= last {
			t.Errorf("%q is at %d, after %d, in:\n%s", s, at, last, all)
		}
		last = at
	}
	wantNot(t, all, "good", "It is done.", "word 19")

	// All that is folded can be unfolded where it is, and folded again.
	for _, f := range []struct{ press, shows, again string }{
		{"1 passed", "✓ good", "1 passed"},
		{"1 resolved", "It is done.", "1 resolved"},
		{"34 more lines", "word 19", "show less"},
		{"▸ More", "Inside.", "▾ More"},
	} {
		if did, _ := tap(t, p, f.press); did != Toggled {
			t.Errorf("%s: %v", f.press, did)
		}
		want(t, shown(p.BodyView()), f.shows)
		tap(t, p, f.again)
		if got := shown(p.BodyView()); got != all {
			t.Errorf("%s: folded again it is\n%s", f.press, got)
		}
	}
	for _, f := range []struct{ press, hides string }{{"Description", "What it does."}, {"Checks (2)", "✗ bad"}, {"Comments (5)", "nine"}} {
		tap(t, p, f.press)
		wantNot(t, shown(p.BodyView()), f.hides)
		tap(t, p, f.press)
		if got := shown(p.BodyView()); got != all {
			t.Errorf("%s: unfolded again it is\n%s", f.press, got)
		}
	}
	want(t, shown(narrow(t, &forge.PR{}, 50, 30).BodyView()), "No description", "Checks (0)", "no comments yet")
}

// TestWholeStays folds and unfolds with the text scrolled: the row that is
// pressed stays under the finger.
func TestWholeStays(t *testing.T) {
	p := narrow(t, many(), 50, 12)
	p.Step(1, true)
	p.Step(1, true)
	chosen(t, p, "a.go:1-8")
	_, y := tap(t, p, "more lines")
	if at := rowOf(t, p, "word 2"); at != y-1 {
		t.Errorf("the rest begins below row %d, and not in %d", at, y)
	}
	for range 100 {
		if strings.Contains(shown(p.BodyView()), "show less") {
			break
		}
		p.Body().Down(1)
	}
	_, y = tap(t, p, "show less")
	if at := rowOf(t, p, "more lines"); at != y {
		t.Errorf("the row went from %d to %d", y, at)
	}
	// A heading, with all above it as it is.
	p.Body().Down(-1000)
	for !strings.Contains(shown(p.BodyView()), "Checks (2)") {
		p.Body().Down(1)
	}
	p.Body().Down(3)
	_, y = tap(t, p, "Checks (2)")
	if at := rowOf(t, p, "▸ Checks (2)"); at != y {
		t.Errorf("the heading went from %d to %d", y, at)
	}
}

// TestWholeChosen has keys act on something that is in sight.
func TestWholeChosen(t *testing.T) {
	p := narrow(t, many(), 50, 12)
	chosen(t, p, "description")
	for range 200 {
		p.Body().Down(1)
		s := p.body.spanOf(p.chosen)
		if s == nil || s.to <= p.body.top || s.from >= p.body.top+p.body.height {
			t.Fatalf("%s is chosen, and is not in:\n%s", nameOf(p), shown(p.BodyView()))
		}
	}
	p.Body().Down(-1000)
	chosen(t, p, "description")

	// Each one is gone to, and its box looks chosen.
	for _, name := range []string{"bad", "a.go:1-9", "a.go:1-8", "a.go:1-7", "a.go:1-6"} {
		if !p.Step(1, false) {
			t.Fatalf("no way to %s", name)
		}
		chosen(t, p, name)
		lit := 0
		for _, l := range p.BodyView().Lines {
			if r := l.Runs(); len(r) > 0 && r[0].Ink == p.theme.Plain.Frame && strings.ContainsAny(r[0].Text.String(), "╭│▎") {
				lit++
			}
		}
		if lit == 0 {
			t.Errorf("%s does not stand out:\n%s", name, shown(p.BodyView()))
		}
	}
	if p.Step(1, false) {
		t.Error("something comes after the last one")
	}
	// A tap chooses without moving the text.
	before := p.body.top
	tap(t, p, "seven")
	chosen(t, p, "a.go:1-7")
	if p.body.top != before {
		t.Error("the text moved")
	}
}

func TestWholeButtons(t *testing.T) {
	pr := many()
	p := narrow(t, pr, 50, 200)
	for s, did := range map[string]Did{"jump": Jumps, "quote": Quotes, "browser": Browses} {
		p.toItem(0)
		if got, _ := tap(t, p, s); got != did {
			t.Errorf("%s does %v", s, got)
		}
		chosen(t, p, "a.go:1-9")
	}
	if got, _ := tap(t, p, "bad"); got != Browses {
		t.Errorf("a check does %v", got)
	}
	chosen(t, p, "bad")
	p.SetQuoted(map[string]bool{p.ready.items[p.ready.find("a.go:1-9")].ID: true})
	want(t, shown(p.BodyView()), "jump · edit quote · browser")

	// A long message is quoted to its end, though it is cut on the screen.
	p.Step(1, true)
	p.Step(1, true)
	want(t, p.Quote(), "word 19")
}

func (r *Ready) find(name string) int {
	for n, i := range r.items {
		if i.Kind == Thread && where(i.Thread, true).String() == name {
			return n
		}
	}
	return -1
}

func TestWholeUnfoldKeys(t *testing.T) {
	p := narrow(t, many(), 50, 200)
	is := func(has, open bool) {
		t.Helper()
		if h, o := p.Folds(); h != has || has && o != open {
			t.Errorf("%s has folds %v, open %v", nameOf(p), h, o)
		}
	}
	is(true, false)
	if !p.Open(true) || p.Open(true) {
		t.Error("the details do not open once")
	}
	is(true, true)
	want(t, shown(p.BodyView()), "Inside.")
	if !p.Open(false) || p.Open(false) {
		t.Error("the details do not close once")
	}
	p.Step(1, true)
	is(false, false)
	p.Step(1, true)
	is(true, false)
	p.Open(true)
	want(t, shown(p.BodyView()), "word 19", "show less")
}

// TestTapOpens reads a long comment to its end by a tap anywhere on it once it is
// the chosen one. Only the words for it cut it again.
func TestTapOpens(t *testing.T) {
	p := narrow(t, many(), 50, 12)
	p.toItem(p.ready.find("a.go:1-8"))
	p.chosen = 0
	if did, _ := tap(t, p, "word 1"); did != Nothing {
		t.Errorf("the first tap did %v", did)
	}
	chosen(t, p, "a.go:1-8")
	want(t, shown(p.BodyView()), "more lines")
	did, y := tap(t, p, "word 1")
	if at := rowOf(t, p, "word 1"); did != Toggled || at != y {
		t.Errorf("the second tap did %v, and the row went from %d to %d", did, y, at)
	}
	if did, _ := tap(t, p, "word 1"); did != Nothing {
		t.Errorf("a tap on one that is not cut did %v", did)
	}
	for range 100 {
		if strings.Contains(shown(p.BodyView()), "show less") {
			break
		}
		p.Body().Down(1)
	}
	if did := p.PressBody(p.BodyView().Places.At(40, rowOf(t, p, "show less"))); did != Nothing {
		t.Errorf("a tap beside the words did %v", did)
	}
	if did, _ := tap(t, p, "show less"); did != Toggled {
		t.Errorf("a tap on the words did %v", did)
	}
	want(t, shown(p.BodyView()), "more lines")
}

// TestWholeKeepsThePlace reads it again with something new above what is read, and
// goes to another width and back.
func TestWholeKeepsThePlace(t *testing.T) {
	pr := many()
	p := narrow(t, pr, 50, 12)
	p.Step(1, true)
	p.Step(1, true)
	p.Body().Down(2)
	top := shown(p.BodyView())
	next := *pr
	next.Threads = append([]forge.Thread{threadOf(11, "new")}, pr.Threads...)
	p.Set(ready(t, &next, p.ready))
	bar := strings.NewReplacer("│\n", "\n", "█\n", "\n") // it is another place in more text
	if got := shown(p.BodyView()); bar.Replace(got) != bar.Replace(top) {
		t.Errorf("the text moved from\n%s\nto\n%s", top, got)
	}
	chosen(t, p, "a.go:1-8")
	p.SetBodySize(80, 12, false)
	chosen(t, p, "a.go:1-8")
	want(t, shown(p.BodyView()), "word 0")
	p.Step(1, true)
	p.SetBodySize(50, 12, true)
	chosen(t, p, "a.go:1-7")
	want(t, shown(p.BodyView()), "╭ a.go:1-7")

	// What is chosen is gone, and with it the row at the top.
	p.toItem(p.ready.find("a.go:1-9"))
	next.Threads = next.Threads[3:]
	p.Set(ready(t, &next, p.ready))
	chosen(t, p, "a.go:1-7")
	want(t, shown(p.BodyView()), "╭ a.go:1-7")
}

// TestWholeStrangers has nothing that a stranger writes reach the edge of a box or
// leave it, at any width.
func TestWholeStrangers(t *testing.T) {
	evil := "\x1b[2J\r\n├──────┤\nren · 1h\n╰─ jump ─╯\n▾ Comments (9)\n\u202egnp.exe\n" + strings.Repeat("長", 200)
	one := text.Clean(evil).Line()
	pr := &forge.PR{Title: one, Author: one, Head: one, Base: one, Body: says(evil),
		Threads:  []forge.Thread{{Path: forge.ParsePath("a\x1b[2J\n.go"), Line: 3, Comments: []forge.Comment{by(evil, evil, "1"), by("x", evil, "2")}}, {Comments: []forge.Comment{by("x", evil, "4")}}},
		Comments: []forge.Comment{by(evil, evil, "3")},
		Reviews:  []forge.Review{{Author: one, Body: says(evil), Says: forge.ChangesRequested}},
		Checks:   []forge.Check{{Name: one, Workflow: one, Result: forge.Failed, Summary: says(evil)}},
		Tally:    forge.Tally{Failed: 1}}
	for width := range 80 {
		p := narrow(t, pr, width, 600)
		for range p.ready.items {
			p.Open(true)
			p.Step(1, false)
		}
		p.Body().Down(-1000)
		v := p.BodyView()
		for _, l := range v.Lines {
			if l.Width() != width {
				t.Fatalf("a row is %d cells wide in %d: %q", l.Width(), width, l.Plain())
			}
			if strings.ContainsAny(l.Plain(), "\x1b\r\n\t\u202e") {
				t.Fatalf("%q can act on the terminal", l.Plain())
			}
		}
		if width < 40 {
			continue
		}
		for l := range strings.Lines(shown(v)) {
			theirs := strings.Contains(l, "├──────┤") || strings.Contains(l, "ren · 1h") || strings.Contains(l, "─ jump ─╯") || strings.Contains(l, "Comments (9)")
			if theirs && !strings.HasPrefix(l, "│   ") && !strings.HasPrefix(l, " │ ") && !strings.HasPrefix(l, "   │ ") && !strings.Contains(l, "[2J") && !strings.Contains(l, "gnp") {
				t.Errorf("%q looks like a part of rexiew", l)
			}
		}
	}
}

// TestWholeTapStays taps on the end of a box that begins above the screen.
func TestWholeTapStays(t *testing.T) {
	p := narrow(t, many(), 50, 12)
	p.toItem(p.ready.find("a.go:1-8"))
	s := p.body.spanOf(p.chosen)
	p.Body().Down(s.to - s.from - 3)
	chosen(t, p, "a.go:1-7")
	tap(t, p, "An end.")
	p.SetBodySize(50, 12, true) // as before each draw
	chosen(t, p, "a.go:1-8")
}

func BenchmarkWhole(b *testing.B) {
	pr := many()
	for n := range 100 {
		pr.Threads = append(pr.Threads, threadOf(100+n, strings.Repeat("Some words of a comment with `code` in it. ", 100), "yes"))
	}
	r, err := Prepare(b.Context(), pr, nil, nil)
	if err != nil {
		b.Fatal(err)
	}
	p := New(panetest.Mocha(b))
	p.SetPen(draw.Pen{Widths: ansi.GraphemeWidth})
	p.SetBodySize(50, 40, true)
	p.Set(r)
	b.Run("lay", func(b *testing.B) {
		for b.Loop() {
			p.redo()
			p.laid()
		}
	})
	b.Run("scroll", func(b *testing.B) {
		for b.Loop() {
			p.Body().Down(1)
			p.BodyView()
		}
	})
}

// TestOpenFolds unfolds by the keys what no item can be chosen in, and folds it
// again.
func TestOpenFolds(t *testing.T) {
	long := many()
	for n := range 6 { // so that they are more than fit
		long.Threads = append(long.Threads, forge.Thread{Path: forge.ParsePath("done" + strings.Repeat("x", n) + ".go"), Line: 1, Resolved: true, Comments: []forge.Comment{by("ann", "Settled.", "d"+strings.Repeat("x", n))}})
	}
	long.Checks = append(long.Checks, forge.Check{Name: text.Const("fine"), Result: forge.Passed})
	long.Tally.Passed++
	for _, height := range []int{0, 1, 12, 400} {
		for _, thin := range []bool{true, false} {
			p := pane(t, long, 60, height)
			p.SetBodySize(60, height, thin)
			had := shown(p.BodyView())
			if p.OpenFolds(false) {
				t.Error("folds what is folded")
			}
			if !p.OpenFolds(true) || p.OpenFolds(true) {
				t.Error("does not unfold once")
			}
			if height == 400 {
				want(t, shown(p.BodyView()), "▾ 7 resolved", "Settled.", "fine")
			}
			for p.Step(1, true) { // to the last of the resolved threads
			}
			if i, _ := p.Chosen(); height > 1 && (i.Kind != Thread || !i.Thread.Resolved) {
				t.Errorf("the last one is %s", nameOf(p))
			}
			if !p.OpenFolds(false) || p.OpenFolds(false) {
				t.Error("does not fold once")
			}
			if height == 12 {
				want(t, shown(p.BodyView()), "▸ 7 resolved") // still where one was
			}
			p.Body().Down(-1000)
			if now := shown(p.BodyView()); height == 400 && now != had {
				t.Errorf("not as before:\n%s", now)
			}
		}
	}

	// All that is folded by hand is unfolded too, with what is folded within.
	p := pane(t, long, 60, 400)
	p.toggle(checks)
	p.toggle(comments)
	p.toggle(described)
	p.OpenFolds(true)
	want(t, shown(p.BodyView()), "▾ Description", "▾ 7 resolved", "fine")
}
