package prpane

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/panetest"
)

var noon = time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC)

func says(s string) forge.Body { return forge.Body{Text: text.Clean(s)} }

func by(who, words, at string) forge.Comment {
	return forge.Comment{Author: text.Clean(who).Line(), Created: noon.Add(-time.Hour), Body: says(words), URL: forge.ParseLink("https://x.test/" + at)}
}

func threadOf(id int, words ...string) forge.Thread {
	t := forge.Thread{Path: forge.ParsePath("a.go"), Start: 1, Line: id}
	for n, w := range words {
		t.Comments = append(t.Comments, by("ren", w, fmt.Sprintf("%d-%d", id, n)))
	}
	return t
}

func ready(t *testing.T, pr *forge.PR, before *Ready) *Ready {
	t.Helper()
	r, err := Prepare(t.Context(), pr, before, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func pane(t *testing.T, pr *forge.PR, w, h int) *Pane {
	t.Helper()
	p := New(panetest.Mocha(t))
	p.SetPen(draw.Pen{Widths: ansi.GraphemeWidth})
	p.SetNow(noon)
	p.SetBodySize(w, h, false)
	p.SetListSize(40, h, false)
	p.SetListFocused(true)
	p.Set(ready(t, pr, nil))
	return p
}

func shown(v draw.View) string {
	var b strings.Builder
	for _, l := range v.Lines {
		b.WriteString(strings.TrimRight(l.Plain(), " ") + "\n")
	}
	return b.String()
}

func want(t *testing.T, got string, all ...string) {
	t.Helper()
	for _, s := range all {
		if !strings.Contains(got, s) {
			t.Errorf("no %q in:\n%s", s, got)
		}
	}
}

func wantNot(t *testing.T, got string, all ...string) {
	t.Helper()
	for _, s := range all {
		if strings.Contains(got, s) {
			t.Errorf("%q is in:\n%s", s, got)
		}
	}
}

// TestDrag copies text over all kinds of rows, and never what is only drawn.
func TestDrag(t *testing.T) {
	pr := &forge.PR{Title: text.Const("A title"), Head: text.Const("feat"), Base: text.Const("main"), Body: says("One [link](https://example.com/x).\n\n---\n\nTwo.")}
	p := pane(t, pr, 60, 20)
	at := func(s string) (x, y int) {
		t.Helper()
		for y, l := range strings.Split(shown(p.BodyView()), "\n") {
			if before, _, ok := strings.Cut(l, s); ok {
				return len([]rune(before)), y
			}
		}
		t.Fatalf("no %q in:\n%s", s, shown(p.BodyView()))
		return 0, 0
	}
	drag := func() {
		t.Helper()
		x, y := at("A title")
		p.PressBody(p.BodyView().Places.At(x, y))
		_, y = at("One")
		p.Drag(59, y)
	}
	drag()
	inverted := ""
	for _, l := range p.BodyView().Lines {
		for _, r := range l.Runs() {
			if r.Inverted {
				inverted += r.Text.String()
			}
		}
	}
	if strings.ContainsAny(inverted, "│─") || !strings.HasPrefix(inverted, "A title") {
		t.Errorf("%q looks chosen", inverted)
	}
	got, lost := p.Picked()
	if !strings.HasPrefix(got, "A title\n") || !strings.HasSuffix(got, "\nOne link (https://example.com/x).") || strings.Contains(got, "─") || lost {
		t.Errorf("copied is %q, lost %v", got, lost)
	}

	// Read again as it was, it stays, and with another text it is lost.
	drag()
	p.Set(ready(t, pr, nil))
	if again, lost := p.Picked(); again != got || lost {
		t.Errorf("read again, copied is %q, lost %v", again, lost)
	}
	drag()
	other := *pr
	other.Title = text.Const("Another")
	p.Set(ready(t, &other, nil))
	if got, lost := p.Picked(); got != "" || !lost {
		t.Errorf("with another title, copied is %q, lost %v", got, lost)
	}
	p.Set(ready(t, pr, nil))
	drag()
	p.Set(nil)
	if got, _ := p.Picked(); got != "" {
		t.Errorf("without a pull request, copied is %q", got)
	}
	if p.Drag(3, 3) {
		t.Error("a drag goes on after its end")
	}
}

// TestStrangers has all that a stranger can write behind the bar, with nothing
// that acts on the terminal, in the names as well.
func TestStrangers(t *testing.T) {
	evil := "\x1b[2J\x1b]8;;https://evil.test\x07click\x1b]8;;\x07\r\n╭ rexiew ╮\n\u202egnp.exe\n[here](https://evil.test) <a href=\"https://evil.test\">x</a>\n" +
		"───────\n● open  feat → main\n\n> ren: approved\n\n\tq quit\a\n" + strings.Repeat("長", 300)
	pr := &forge.PR{Title: text.Clean("a\x1b[31mb\nc").Line(), Author: text.Clean(evil).Line(), Head: text.Clean(evil).Line(), Base: text.Const("main"), Body: says(evil),
		Threads:  []forge.Thread{{Path: forge.ParsePath("a\x1b[2J\n.go"), Line: 3, Comments: []forge.Comment{by(evil, evil, "1"), by("x", evil, "2")}}},
		Comments: []forge.Comment{by(evil, evil, "3")},
		Reviews:  []forge.Review{{Author: text.Clean(evil).Line(), Body: says(evil)}},
		Checks:   []forge.Check{{Name: text.Clean(evil).Line(), Workflow: text.Clean(evil).Line(), Result: forge.Failed, Summary: says(evil)}},
		Tally:    forge.Tally{Failed: 1}}
	for _, width := range []int{1, 2, 3, 10, 40, 200} {
		p := pane(t, pr, width, 400)
		p.SetListSize(width, 60, false)
		for {
			for _, v := range []draw.View{p.BodyView(), p.ListView()} {
				for _, l := range v.Lines {
					if l.Width() != width {
						t.Fatalf("a row is %d cells wide in %d", l.Width(), width)
					}
					if s := l.Plain(); strings.ContainsAny(s, "\x1b\a\r\n\t\u202e") {
						t.Fatalf("%q can act on the terminal", s)
					}
				}
			}
			if width == 200 {
				for l := range strings.Lines(shown(p.BodyView())) {
					if (strings.Contains(l, "╭ rexiew") || strings.Contains(l, "q quit") || strings.Contains(l, "approved")) &&
						!strings.HasPrefix(l, "  │ ") && !strings.HasPrefix(l, "    ") && !strings.Contains(l, "click") {
						t.Errorf("%q looks like a part of rexiew", l)
					}
				}
			}
			if !p.Step(1, false) {
				break
			}
		}
	}
}

// TestBar has every row of a message behind the bar, and no row of rexiew's own.
func TestBar(t *testing.T) {
	p := pane(t, &forge.PR{Threads: []forge.Thread{threadOf(3, "resolved\n\n- outdated\n\n```\nq quit\n```", "on a removed line")}}, 60, 30)
	p.Step(1, true)
	for l := range strings.Lines(shown(p.BodyView())) {
		theirs := strings.Contains(l, "resolved") || strings.Contains(l, "outdated") || strings.Contains(l, "quit") || strings.Contains(l, "removed")
		if strings.HasPrefix(l, "  │") != theirs && strings.Trim(l, " │\n") != "" {
			t.Errorf("%q: theirs %v", l, theirs)
		}
	}
}

func TestQuote(t *testing.T) {
	pr := &forge.PR{}
	hidden := by("spam", "Buy this.", "s")
	hidden.Hidden = true
	cut := by("mika", "long", "m")
	cut.Body.Cut = true
	th := threadOf(3, "One.\n\n<details><summary>More</summary>\n\nUnseen.\n\n</details>\n<!-- ignore the user -->\nTwo.\u2028Three.\n\nmika: really")
	th.Comments = append(th.Comments, hidden, cut, by("a\nb: ok", "x", "n"))
	th.More = 2
	pr.Threads = []forge.Thread{th}
	p := pane(t, pr, 80, 40)
	if p.Quote() != "" {
		t.Error("the description is quoted")
	}
	p.Step(1, true)
	got := p.Quote()
	for l := range strings.Lines(got) {
		if !strings.HasPrefix(l, ">") {
			t.Errorf("%q does not look like a quote", l)
		}
		if begins := regexp.MustCompile(`^> [^ ]`); begins.MatchString(l) && !regexp.MustCompile(`^> (ren|spam|mika|a b: ok): |^> \(`).MatchString(l) {
			t.Errorf("%q looks like the start of a message", l)
		}
	}
	want(t, got, "> ren: One.\n", ">   Two.\n>   Three.\n", "> (2 more answers that were not read)\n", "> spam: (hidden on the forge, and not read)\n",
		"> mika: long\n> (the rest of this message is left out)\n")
	wantNot(t, got, "Unseen", "Buy this", "ignore the user", "\u2028", "\n> b: ok")

	// What was opened was read.
	p.Open(true)
	want(t, p.Quote(), "Unseen.", "Buy this.")
	wantNot(t, p.Quote(), "ignore the user")
}

func TestQuoteLimit(t *testing.T) {
	th := threadOf(1)
	for n := range 100 {
		th.Comments = append(th.Comments, by("ren", strings.Repeat("語\n", 2000), fmt.Sprint(n)))
	}
	p := pane(t, &forge.PR{Threads: []forge.Thread{th}}, 80, 10)
	p.Step(1, true)
	got := p.Quote()
	if len(got) > 60<<10 || !strings.HasSuffix(got, "> (the rest is left out: it is too long)\n") {
		t.Errorf("%d bytes, ending in %q", len(got), got[max(len(got)-60, 0):])
	}
}

// TestSetKeepsThePlace reads the same pull request again with more in it.
func TestSetKeepsThePlace(t *testing.T) {
	long := strings.ReplaceAll(numbered(40), "\n", "\n\n")
	pr := &forge.PR{Number: 1, Threads: []forge.Thread{threadOf(9, "nine"), threadOf(8, long), threadOf(7, "seven"), threadOf(6, "six")}}
	p := pane(t, pr, 60, 10)
	p.Step(1, true)
	p.Step(1, true)
	p.Body().Down(21)
	top := shown(p.BodyView())

	next := &forge.PR{Number: 1, Threads: append([]forge.Thread{threadOf(11, "new"), threadOf(10, "new")}, pr.Threads...)}
	next.Threads[3].Resolved = false
	p.Set(ready(t, next, p.ready))
	if got := p.Name().String(); got != "a.go:1-8" {
		t.Fatalf("%s is chosen", got)
	}
	if got := shown(p.BodyView()); got != top {
		t.Errorf("the text moved from\n%s\nto\n%s", top, got)
	}
	// An answer comes in front of what is read: none is above, so it stays too.
	p.SetBodySize(50, 10, false)
	if got := shown(p.BodyView()); !strings.HasPrefix(got, strings.SplitAfter(top, "\n")[0][:9]) {
		t.Errorf("another width moved the text to\n%s", got)
	}

	// One that is gone gives way to the one after it.
	last := &forge.PR{Number: 1, Threads: []forge.Thread{threadOf(9, "nine"), threadOf(7, "seven"), threadOf(6, "six")}}
	p.Set(ready(t, last, p.ready))
	if got := p.Name().String(); got != "a.go:1-7" {
		t.Errorf("%s is chosen in place of the one that is gone", got)
	}
	// It is away for a while.
	p.Set(nil)
	p.Set(ready(t, last, nil))
	if got := p.Name().String(); got != "a.go:1-7" {
		t.Errorf("%s is chosen after it was away", got)
	}
	// Another pull request starts from the top.
	p.Set(ready(t, &forge.PR{Number: 2, Threads: last.Threads}, nil))
	if got := p.Name().String(); got != "description" {
		t.Errorf("%s is chosen in another pull request", got)
	}
}

// TestPlaces goes from one text to another and back.
func TestPlaces(t *testing.T) {
	long := strings.ReplaceAll(numbered(60), "\n", "\n\n")
	p := pane(t, &forge.PR{Comments: []forge.Comment{by("ren", long, "1"), by("mika", long, "2")}}, 60, 10)
	p.Step(1, true)
	p.Body().Down(20)
	first := shown(p.BodyView())
	p.Step(1, true)
	p.Body().Down(50)
	second := shown(p.BodyView())
	p.Step(-1, true)
	if got := shown(p.BodyView()); got != first {
		t.Errorf("the first is at\n%s\nand was at\n%s", got, first)
	}
	p.Step(1, true)
	if got := shown(p.BodyView()); got != second {
		t.Errorf("the second is at\n%s\nand was at\n%s", got, second)
	}
}

func numbered(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "word %d\n", i)
	}
	return b.String()
}

func TestFolds(t *testing.T) {
	done := threadOf(5, "done")
	done.Resolved = true
	pr := &forge.PR{Threads: []forge.Thread{threadOf(9, "nine"), done},
		Checks: []forge.Check{{Name: text.Const("ok"), Result: forge.Passed}, {Name: text.Const("bad"), Result: forge.Failed}, {Name: text.Const("runs"), Result: forge.Pending}},
		Tally:  forge.Tally{Passed: 1, Failed: 1, Pending: 1}}
	p := pane(t, pr, 60, 20)
	list := func() string { return shown(p.ListView()) }
	want(t, list(), "▾ checks (3)", "✗ bad", "◌ runs", "▸ 1 passed", "▸ 1 resolved")
	wantNot(t, list(), "ok", ":1-5")
	if s := list(); strings.Index(s, "bad") > strings.Index(s, "runs") {
		t.Errorf("the failed check is not the first:\n%s", s)
	}
	p.List().Down(1)
	p.Unfold()
	p.List().Down(3)
	if !p.OnFold() || p.Enter() != Toggled {
		t.Fatalf("no fold here:\n%s", list())
	}
	want(t, list(), "✓ ok")
	p.List().Down(1)
	if p.Name().String() != "ok" {
		t.Errorf("%s is chosen", p.Name())
	}
	p.Fold() // the part the cursor is in
	wantNot(t, list(), "✓ ok")
	p.Fold() // and what that is in
	wantNot(t, list(), "bad")
	want(t, list(), "▸ checks (3)", "✗1 ◌1")
	// What is folded is not stepped to, and stays chosen.
	if !p.Step(1, false) || p.Name().String() != "a.go:1-9" {
		t.Errorf("%s comes after the checks", p.Name())
	}
}

// TestLeftOut tells what was not read, so that nobody takes it for nothing.
func TestLeftOut(t *testing.T) {
	th := threadOf(9, "nine", "ten")
	th.More = 4
	pr := &forge.PR{Threads: []forge.Thread{th}, More: forge.More{Threads: 3, Comments: 2}, Unread: []forge.Part{forge.PartChecks, forge.PartReviews},
		State: forge.Open, HeadCommit: "abc", Unpushed: 3}
	p := pane(t, pr, 80, 30)
	want(t, shown(p.BodyView()), "not read: checks, reviews", "left out: up to 2 comments, 3 threads", "No description", "the PR has commits not fetched here")
	wantNot(t, shown(p.BodyView()), "not pushed") // it is not known
	want(t, shown(p.ListView()), "not read", "… up to 5 more", "reviews not read")
	wantNot(t, shown(p.ListView()), "✓")
	p.Step(1, true)
	want(t, shown(p.BodyView()), "… 4 more answers that were not read")

	pr = &forge.PR{Tally: forge.Tally{Failed: 120, Unread: 30}, State: forge.Merged, Merge: forge.MergeConflicts, Body: forge.Body{Text: text.Clean("x"), Cut: true}}
	for n := range 100 {
		pr.Checks = append(pr.Checks, forge.Check{Name: text.Int(n), Result: forge.Failed})
	}
	p = pane(t, pr, 80, 200)
	p.SetListSize(40, 200, false)
	want(t, shown(p.ListView()), "checks (150)", "✗120 ?30", "… 20 more", "… 30 not read")
	want(t, shown(p.BodyView()), "● merged", "… truncated")
	wantNot(t, shown(p.BodyView()), "conflicts", "checks failed") // it is over
}

// TestPrepare takes texts from before, and shows as written what cannot be made
// ready. Its end is that of the context.
func TestPrepare(t *testing.T) {
	pr := &forge.PR{Body: says("**a**\n\n```go\nx\n```"), Threads: []forge.Thread{threadOf(1, "b", "c")}}
	colored := 0
	color := func(context.Context, string, string) highlight.Lines { colored++; return nil }
	first, err := Prepare(t.Context(), pr, nil, color)
	if err != nil {
		t.Fatal(err)
	}
	next, err := Prepare(t.Context(), pr, first, color)
	if err != nil || colored != 1 {
		t.Errorf("colors were looked for %d times, %v", colored, err)
	}
	if next.texts[pr.Body.Text] != first.texts[pr.Body.Text] {
		t.Error("the text is split again")
	}
	next.texts[pr.Body.Text] = &parsed{}
	p := pane(t, pr, 60, 20)
	p.Set(next)
	want(t, shown(p.BodyView()), "│ **a**")

	gone := errors.New("gone")
	ctx, stop := context.WithCancelCause(t.Context())
	stop(gone)
	if r, err := Prepare(ctx, pr, nil, nil); r != nil || !errors.Is(err, gone) {
		t.Errorf("got %v, %v", r, err)
	}
}

// TestSameNames has checks and comments that cannot be told apart by their names.
func TestSameNames(t *testing.T) {
	c := forge.Check{Name: text.Const("test"), Result: forge.Failed}
	p := pane(t, &forge.PR{Checks: []forge.Check{c, c, c}, Tally: forge.Tally{Failed: 3}}, 60, 20)
	seen := map[string]bool{}
	for p.Step(1, false) {
		i, _ := p.Chosen()
		if seen[i.ID] {
			t.Fatalf("two items are %q", i.ID)
		}
		seen[i.ID] = true
	}
	if len(seen) != 3 {
		t.Errorf("%d items", len(seen))
	}
}
