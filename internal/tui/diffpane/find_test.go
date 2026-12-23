package diffpane

import (
	"fmt"
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

func wantFound(t *testing.T, p *Pane, after string, at, n int) {
	t.Helper()
	if a, b := p.Found(); a != at || b != n {
		t.Errorf("after %s it is %d of %d, want %d of %d", after, a, b, at, n)
	}
}

// hills is a file with needles on lines 5, 60 (removed), 61, 100 and 195, of
// which only those by 60 are not folded away.
func hills(t *testing.T) Content {
	needle := map[int]string{5: "needle 5\n", 60: "a needle that goes\n", 61: "Needle 61\n", 100: "needle 100, needle\n", 195: "needle 195\n"}
	old := numbered(200, needle)
	now := strings.Replace(old, "a needle that goes\n", "what comes\n", 1)
	return file(t, "x", old, strings.Replace(now, "line 150\n", "line 150 changed\n", 1))
}

func TestFindWhileTyping(t *testing.T) {
	p := show(t, hills(t), settings(), 100, 30)
	p.Down(2) // to line 61
	start := marked(t, p)
	folds := len(p.items)
	p.StartFind()
	p.Find("need")
	wantMarked(t, p, "typing", "61 61 Needle 61")
	wantFound(t, p, "typing", 3, 5)
	p.Find("needle that")
	wantMarked(t, p, "typing on: from the top", "60 - a needle that goes")
	p.Find("needle 100") // only in a fold: counted, and not gone to
	wantFound(t, p, "words in a fold", 0, 1)
	if got := marked(t, p); got != start || len(p.items) != folds {
		t.Errorf("the cursor is on %q and there are %d items, want it back on %q and %d", got, len(p.items), start, folds)
	}
	p.Find("nowhere")
	wantFound(t, p, "words that are not there", 0, 0)
	if got := marked(t, p); got != start {
		t.Errorf("the cursor is on %q, want it back on %q", got, start)
	}
	p.Find("Need") // a capital counts
	wantFound(t, p, "a capital", 1, 1)
}

func TestNextFound(t *testing.T) {
	p := show(t, hills(t), settings(), 100, 30)
	p.StartFind()
	p.Find("needle")
	for i, want := range []string{"61 61 Needle 61", "100 100 needle 100, needle", "195 195 needle 195", "5 5 needle 5", "60 - a needle that goes"} {
		p.NextFound(1)
		wantMarked(t, p, fmt.Sprintf("the next, %d times", i+1), want)
	}
	wantFound(t, p, "going around", 2, 5)
	p.NextFound(-1)
	wantMarked(t, p, "the one before", "5 5 needle 5")
	p.NextFound(-1)
	wantMarked(t, p, "the one before the first", "195 195 needle 195")
	p.EndFind()
	wantMarked(t, p, "the end", "195 195 needle 195")
	wantFound(t, p, "the end", 0, 0)
}

// What is gone to from far away comes to a third of the height, and what is in
// sight does not move the lines.
func TestLandAtAThird(t *testing.T) {
	p := show(t, hills(t), settings(), 100, 30)
	p.StartFind()
	p.Find("needle")
	p.NextFound(1)
	top := p.top
	p.NextFound(-1)
	if p.top != top {
		t.Error("the lines moved though the next one was in sight")
	}
	p.NextFound(1)
	p.NextFound(1)
	if y := at(t, p, "needle 100"); y != 10 {
		t.Errorf("line 100 is in row %d of 30, want it at a third", y)
	}
	if !p.ToLine(130) || at(t, p, "line 130") != 10 {
		t.Errorf("line 130 is in row %d of 30, want it at a third", at(t, p, "line 130"))
	}
}

func TestToLineOfBothVersions(t *testing.T) {
	c := file(t, "x", numbered(100, nil), numbered(100, map[int]string{50: "", 51: "", 52: "new\n"}))
	for _, view := range []string{config.ViewUnified, config.ViewSplit} {
		s := settings()
		s.View = view
		p := show(t, c, s, 170, 20)
		for _, g := range []struct{ to, now int }{{50, 50}, {1, 1}, {0, 1}, {-3, 1}, {49, 49}, {98, 98}, {1 << 40, 98}, {30, 30}} {
			if !p.ToLine(g.to) {
				t.Fatalf("no line %d", g.to)
			}
			if c, _ := p.Cursor(); c.New != g.now || c.Folded != 0 {
				t.Errorf("%s: going to %d gives %+v, want line %d", view, g.to, c, g.now)
			}
			if marked(t, p) == "" {
				t.Errorf("%s: line %d is not in sight", view, g.to)
			}
		}
		if n := p.LastLine(); n != 98 {
			t.Errorf("the last line is %d, want 98", n)
		}
	}
	gone := file(t, "x", numbered(30, nil), "")
	gone.Deleted = true
	p := show(t, gone, settings(), 100, 10)
	if !p.ToLine(20) || p.LastLine() != 30 {
		t.Errorf("a file that is gone has %d lines to go to", p.LastLine())
	}
	wantMarked(t, p, "going to a line that is gone", "20 - line 20")
	if p = show(t, Content{Note: Empty()}, settings(), 100, 10); p.ToLine(1) || p.LastLine() != 0 {
		t.Error("there is a line to go to in a note")
	}
}

func TestLineNow(t *testing.T) {
	c := file(t, "x", numbered(30, nil), numbered(30, map[int]string{10: "", 11: "", 30: ""}))
	p := show(t, c, settings(), 100, 30)
	for _, g := range []struct {
		row  string
		want int
	}{{"line 11", 10}, {"line 9", 9}, {"⋯ 6", 1}, {"line 30", 27}} {
		press(t, p, 20, g.row)
		if g.row == "⋯ 6" { // which the press opened
			p.CloseFold()
		}
		if n := p.LineNow(); n != g.want {
			t.Errorf("on %q the line is %d, want %d", g.row, n, g.want)
		}
	}
}

func TestFoundColors(t *testing.T) {
	c := colored(t, "x.go", "package x\n\nvar a = 1\n", "package x\n\nvar\ta, Alpha = 1, 2 // alpha\nvar alpha = 3\n")
	p := show(t, c, settings(), 100, 10)
	p.StartFind()
	p.Find("alpha")
	strong := draw.Style{Ink: p.theme.MatchCursor.Text, Ground: p.theme.MatchCursor.Ground, Bold: true}
	weak := draw.Style{Ink: p.theme.Match.Text, Ground: p.theme.Match.Ground}
	for _, w := range []struct {
		row, s string
		want   draw.Style
	}{{"Alpha = 1", "Alpha", strong}, {"Alpha = 1", "alpha", strong}, {"alpha = 3", "alpha", weak}} {
		if got := styleOf(t, p, w.row, w.s); got != w.want {
			t.Errorf("%q in %q is %v, want %v", w.s, w.row, got, w.want)
		}
	}
	kept := styleOf(t, p, "alpha = 3", "var")
	p.EndFind()
	if got := styleOf(t, p, "alpha = 3", "var"); got != kept || styleOf(t, p, "alpha = 3", "alpha") == weak {
		t.Error("a mark stays after the end, or took the place of another color")
	}
}

// The words can be far to the right of a line that does not wrap, and far down
// in one that does.
func TestFoundInALongLine(t *testing.T) {
	long := strings.Repeat("あいう ", 300) + "needle" + strings.Repeat(" x", 300)
	c := file(t, "x", "one\n", "one\n"+long+"\nNeedle\n")
	for _, wrap := range []bool{true, false} {
		s := settings()
		s.Wrap = wrap
		for _, w := range []int{40, 170} {
			p := show(t, c, s, w, 8)
			p.StartFind()
			p.Find("needle")
			if !strings.Contains(strings.Join(screen(t, p), "\n"), "needle") {
				t.Errorf("wrap %v, %d wide: the words are out of sight:\n%s", wrap, w, strings.Join(screen(t, p), "\n"))
			}
			p.NextFound(1)
			if !strings.Contains(strings.Join(screen(t, p), "\n"), "Needle") {
				t.Errorf("wrap %v, %d wide: the short line is out of sight:\n%s", wrap, w, strings.Join(screen(t, p), "\n"))
			}
		}
	}
}

func TestFindInRendered(t *testing.T) {
	c, r := guide(t)
	c.Rendered = r
	p := show(t, c, settings(), 80, 20)
	p.StartFind()
	p.Find("doubt")
	wantFound(t, p, "words in a quote", 1, 1)
	if !strings.Contains(marked(t, p), "Ask when in doubt") {
		t.Errorf("the cursor is on %q", marked(t, p))
	}
	fill := p.theme.MatchCursor
	if got := styleOf(t, p, "Ask when", "doubt"); got.Ground != fill.Ground || got.Ink != fill.Text {
		t.Errorf("the words are %v, want them marked", got)
	}
	if !p.ToLine(8) || !strings.Contains(marked(t, p), "It asks for a name") && !strings.Contains(marked(t, p), "Run the script once") {
		t.Errorf("line 8 is in %q", marked(t, p))
	}
	if n := p.LineNow(); n != 7 {
		t.Errorf("the block starts at line %d, want 7", n)
	}
}

// The file can be written to while one searches in it.
func TestFindInAFileReadAgain(t *testing.T) {
	old := numbered(40, map[int]string{20: "needle\n"})
	p := show(t, file(t, "x", old, old+"end\n"), settings(), 100, 60)
	p.ToLine(30)
	p.StartFind()
	p.Find("needle")
	wantMarked(t, p, "typing", "20 20 needle")
	p.Show(file(t, "x", old, "new needle\nnew\n"+strings.Replace(old, "needle", "straw", 1)+"end\n"), p.Place())
	wantFound(t, p, "reading it again", 0, 2) // one is only in the old version now
	p.Find("nothing")
	wantMarked(t, p, "words that are not there", "30 32 line 30")
	p.Find("needle")
	p.Show(file(t, "y", "", "a\nneedle\n"), Place{})
	wantFound(t, p, "another file", 0, 1)
	p.Find("nothing")
	wantMarked(t, p, "words that are not in it", "1 + a")
}

func TestMarkWords(t *testing.T) {
	pen := draw.Pen{}
	fill := theme.Fill{}
	for _, c := range []struct{ line, words, want string }{
		{"one two one", "one", "[one] two [one]"},
		{"日本語 Go", "本", "日[本]語 Go"},
		{"none", "x", "none"},
	} {
		l := pen.Line(draw.Run{Text: text.Code(c.line[:len(c.line)/2/3*3]), Style: draw.Style{Italic: true}}, draw.Run{Text: text.Code(c.line[len(c.line)/2/3*3:]), Style: draw.Style{Italic: true}})
		var got strings.Builder
		open := false
		for _, r := range MarkWords(pen, l, c.words, fill, true).Runs() {
			if r.Bold != open {
				got.WriteString(map[bool]string{true: "[", false: "]"}[r.Bold])
				open = r.Bold
			}
			got.WriteString(r.Text.String())
		}
		if open {
			got.WriteString("]")
		}
		if got.String() != c.want {
			t.Errorf("%q in %q gives %q, want %q", c.words, c.line, got.String(), c.want)
		}
	}
}
