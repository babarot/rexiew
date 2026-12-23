package diffpane

import (
	"strings"
	"testing"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// cellOf is the first cell of s in the pane, looked for from cell min on.
func cellOf(t testing.TB, p *Pane, s string, least int) (x, y int) {
	t.Helper()
	for y, l := range p.View().Lines {
		plain := l.Plain()
		for from := 0; ; from += len(s) {
			n := strings.Index(plain[from:], s)
			if n < 0 {
				break
			}
			from += n
			if x := p.pen.Width(text.Code(plain[:from])); x >= least {
				return x, y
			}
		}
	}
	t.Fatalf("no %q in:\n%s", s, strings.Join(screen(t, p), "\n"))
	return 0, 0
}

// inverted is what looks chosen, by rows.
func inverted(p *Pane) string {
	var rows []string
	for _, l := range p.View().Lines {
		row := ""
		for _, r := range l.Runs() {
			if r.Inverted {
				row += r.Text.String()
			}
		}
		if row != "" {
			rows = append(rows, row)
		}
	}
	return strings.Join(rows, "\n")
}

// dragText drags from the first character of one text to the last of another.
func dragText(t testing.TB, p *Pane, from, to string) {
	t.Helper()
	x, y := cellOf(t, p, from, 0)
	p.Press(p.View().Places.At(x, y), false)
	x, y = cellOf(t, p, to, 0)
	p.Drag(x+p.pen.Width(p.shown(to))-1, y)
}

// released is the release of the mouse, as the program tells of it.
func released(p *Pane) (string, bool) {
	s, lost := p.Picked()
	p.Release()
	return s, lost
}

func wantCopy(t testing.TB, p *Pane, what, want string) {
	t.Helper()
	if got, lost := released(p); got != want || lost {
		t.Errorf("%s copies %q, lost %v; want %q", what, got, lost, want)
	}
	if got := inverted(p); got != "" {
		t.Errorf("%s: after the release %q looks chosen", what, got)
	}
}

func TestPickCode(t *testing.T) {
	for _, view := range []string{config.ViewUnified, config.ViewSplit} {
		s := settings()
		s.View = view
		p := show(t, cart(t), s, 168, 40)
		dragText(t, p, "Total() (", "len(c.items) == 0 {")
		if got, want := inverted(p), "Total() (int, error) {\n    if len(c.items) == 0 {"; got != want {
			t.Errorf("%s: %q looks chosen, want %q", view, got, want)
		}
		wantCopy(t, p, view, "Total() (int, error) {\n\tif len(c.items) == 0 {")
		if len(p.items) != len(p.lines) {
			t.Error("a drag over the text offers to comment")
		}

		// Up is as good as down.
		x, y := cellOf(t, p, "return 0, ErrEmpty", 0)
		p.Press(p.View().Places.At(x+5, y), false)
		p.Drag(x-4+2, y-1)
		if got, _ := released(p); !strings.HasSuffix(got, " == 0 {\n\t\treturn") {
			t.Errorf("%s: dragging up copies %q", view, got)
		}

		// A character of several cells goes in whole, and a click is none.
		x, y = cellOf(t, p, "return 0, ErrEmpty", 0)
		p.Press(p.View().Places.At(x-1, y), false)
		p.Drag(x, y)
		wantCopy(t, p, "a tab", "\tr")
		p.Press(p.View().Places.At(x, y), false)
		p.Drag(x+9, y)
		p.Drag(x, y)
		if got := inverted(p); got != "" {
			t.Errorf("%q looks chosen where the mouse went down", got)
		}
		wantCopy(t, p, "going back", "")
		if len(p.items) == len(p.lines) {
			t.Error("a click does not offer to comment")
		}
	}
}

// TestPickSide takes only the side it began on.
func TestPickSide(t *testing.T) {
	p := show(t, file(t, "a", "same\none\ntwo\nthree\nend\n", "same\n1\nend\n"), splitView(), 168, 20)
	x, y := cellOf(t, p, "same", 0)
	p.Press(p.View().Places.At(x, y), false)
	p.Drag(150, y+4)
	wantCopy(t, p, "the old side", "same\none\ntwo\nthree\nend")
	x, _ = cellOf(t, p, "same", 80)
	p.Press(p.View().Places.At(x, y), false)
	p.Drag(150, y+4)
	wantCopy(t, p, "the new side", "same\n1\nend")
	p.Press(p.View().Places.At(x, y), false)
	p.Drag(150, y+3) // on a line that is only on the other side
	wantCopy(t, p, "up to an empty side", "same\n1")
	p.Press(p.View().Places.At(x, y), false)
	p.Drag(0, y+1)
	wantCopy(t, p, "past the left", "same")
}

func TestPickWrapped(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("words of a long line ", 20))
	c := file(t, "a", "x\n", long+"   \nlast\n")
	p := show(t, c, settings(), 80, 20)
	x, y := cellOf(t, p, "words", 0)
	p.Press(p.View().Places.At(x, y), false)
	_, y = cellOf(t, p, "last", 0)
	p.Drag(79, y)
	wantCopy(t, p, "a line in several rows", long+"\nlast")
	if n := strings.Count(strings.Join(screen(t, p), "\n"), "words"); n < 20 {
		t.Fatalf("the line is not wrapped, %d", n)
	}

	s := settings()
	s.Wrap = false
	p = show(t, c, s, 80, 20)
	for range 2 {
		if !p.Sideways(1) {
			t.Fatal("it does not scroll sideways")
		}
	}
	x = p.codeAt(0)
	_, y = cellOf(t, p, "…", 0)
	p.Press(p.View().Places.At(x, y), false)
	p.Drag(x+4, y)
	if got, want := inverted(p), long[16:21]; got != want {
		t.Errorf("%q looks chosen, want %q", got, want)
	}
	wantCopy(t, p, "scrolled sideways", strings.TrimRight(long[16:21], " "))
	p.Sideways(-100)
	if p.across != 0 {
		t.Errorf("%d cells are past the left", p.across)
	}
	p.Sideways(1000)
	if p.across != p.maxAcross() {
		t.Errorf("%d cells are past the left, of %d", p.across, p.maxAcross())
	}
	if p = show(t, c, settings(), 80, 20); p.Sideways(1) {
		t.Error("lines that wrap scroll sideways")
	}
}

// TestPickHidden copies nothing that cannot be seen, as a copy of the comments
// does not.
func TestPickHidden(t *testing.T) {
	p := show(t, file(t, "a", "x\n", "a\u202eb\x1b[31mc\u2028d\U000e0041e 日本 e\u0301 \u202e\n"), settings(), 120, 10)
	dragText(t, p, "a<", "e\u0301")
	wantCopy(t, p, "a line", "ab[31mc de 日本 e\u0301")
	dragText(t, p, "a<", "\u0301 <U+202E>")
	wantCopy(t, p, "blanks before what is not seen", "ab[31mc de 日本 e\u0301")
	x, y := cellOf(t, p, "本", 0)
	p.Press(p.View().Places.At(x+1, y), false)
	p.Drag(x-1, y)
	wantCopy(t, p, "wide characters", "日本")
}

// TestPickAcross goes over folds, boxes and how a line ends, and takes none.
func TestPickAcross(t *testing.T) {
	c := long(t)
	p := show(t, withComments(c, on(t, c, "x", "line 60", "line 60", "a remark")), settings(), 122, 80)
	x, y := cellOf(t, p, "line 60", 0)
	p.Press(p.View().Places.At(x, y-1), false)
	p.Drag(x+6, at(t, p, "a remark")+3)
	got, _ := released(p)
	if !strings.HasPrefix(got, "line 59\nline 60") || strings.Contains(got, "remark") || strings.Contains(got, "comment") {
		t.Errorf("over a comment it copies %q", got)
	}

	p = show(t, file(t, "a", "a\n", "b"), settings(), 100, 10)
	y = at(t, p, "no newline")
	x, _ = cellOf(t, p, "b", 0)
	p.Press(p.View().Places.At(x, y), false)
	p.Drag(99, y)
	if got := inverted(p); got != "b" {
		t.Errorf("%q looks chosen", got)
	}
	wantCopy(t, p, "the last line", "b")
}

func TestPickFold(t *testing.T) {
	p := show(t, long(t), settings(), 122, 80)
	fold := p.folds[1]
	if fold.open || fold.start == 0 {
		t.Fatalf("the fold is %+v", fold)
	}
	i := int(p.itemOf[fold.start])
	p.scrollTo(p.tops[i] - 5)
	x, y := p.codeAt(0), p.tops[i]-p.top
	p.Press(p.View().Places.At(x, y-1), false)
	p.Drag(119, y+1)
	rows := p.content.Diff.Rows
	wantCopy(t, p, "over a fold", rows[fold.start-1].Text+"\n"+rows[fold.end].Text)
}

// TestPickPastTheEdge scrolls for as long as there is more.
func TestPickPastTheEdge(t *testing.T) {
	p := show(t, cart(t), settings(), 122, 12)
	p.scrollTo(0)
	p.Press(p.View().Places.At(30, 9), false)
	n := 0
	for ; p.Drag(119, p.height+3); n++ {
		if n > 200 {
			t.Fatal("it goes on without end")
		}
	}
	if n == 0 || p.top != p.total()-p.height {
		t.Errorf("%d steps, and %d of %d rows are above", n, p.top, p.total())
	}
	if got, _ := released(p); !strings.Contains(got, "sum += it.Price * it.Qty\n") {
		t.Errorf("it copies %q", got)
	}
}

// TestPickReread keeps what is chosen while its ends are what they were.
func TestPickReread(t *testing.T) {
	old := numbered(30, nil)
	now := func(with map[int]string) Content { return file(t, "a", old, numbered(30, with)) }
	p := show(t, now(map[int]string{10: "ten\n"}), settings(), 100, 30)
	start := func() {
		t.Helper()
		dragText(t, p, "line 9", "line 12")
	}
	start()
	p.Show(now(map[int]string{3: "a\nb\n", 10: "10!\n"}), p.Place())
	if got := inverted(p); !strings.HasPrefix(got, "line 9\n") || !strings.HasSuffix(got, "line 12") {
		t.Errorf("read again, %q looks chosen", got)
	}
	if got, lost := released(p); lost || !strings.Contains(got, "10!") || !strings.HasPrefix(got, "line 9\n") {
		t.Errorf("read again, it copies %q, lost %v", got, lost)
	}
	start()
	p.Show(now(map[int]string{12: "12\n"}), p.Place())
	if got, lost := released(p); got != "" || !lost {
		t.Errorf("with another last line, it copies %q, lost %v", got, lost)
	}
	p.Show(now(map[int]string{10: "ten\n"}), p.Place())
	start()
	p.Show(cart(t), Place{})
	if got, lost := released(p); got != "" || lost {
		t.Errorf("another file copies %q, lost %v", got, lost)
	}
}

// TestPickNot is where the mouse chooses no text.
func TestPickNot(t *testing.T) {
	p := show(t, cart(t), settings(), 50, 40)
	dragText(t, p, "sum := 0", "it.Qty")
	wantCopy(t, p, "a narrow screen", "")
	p = show(t, cart(t), settings(), 122, 40)
	dragText(t, p, "sum := 0", "it.Qty")
	p.Write(Comment{From: p.cursor, To: p.cursor})
	wantCopy(t, p, "writing", "")
	p = show(t, cart(t), settings(), 122, 40)
	dragText(t, p, "sum := 0", "it.Qty")
	p.Unpick()
	wantCopy(t, p, "something else", "")
}

func TestPickRendered(t *testing.T) {
	p := showBlocks(t, 80, 60)
	dragText(t, p, "asks for", "迷")
	if got := inverted(p); strings.Contains(got, "▎") || !strings.Contains(got, "\n") {
		t.Errorf("%q looks chosen", got)
	}
	got, _ := released(p)
	if !strings.HasPrefix(got, "asks for a name, and writes config.toml to the folder (https://example.com/folder). 名前は") || strings.Contains(got, "\n") {
		t.Errorf("a paragraph is %q", got)
	}
	dragText(t, p, "• first", "twice")
	if got, _ := released(p); !strings.HasPrefix(got, "• first\n• second\n") || !strings.HasSuffix(got, "Use\nfunc main() {\n    run(\"cart\", 2) // twice") {
		t.Errorf("a list and code are %q", got)
	}
	x, y := cellOf(t, p, "Ask when", 0)
	p.Press(p.View().Places.At(blockLead, y), false)
	p.Drag(x+2, y)
	if got := inverted(p); got != "Ask" {
		t.Errorf("of a quote %q looks chosen", got)
	}
	wantCopy(t, p, "a quote", "Ask")
}

// TestLinks tells where each link goes, wherever it is broken.
func TestLinks(t *testing.T) {
	p := showBlocks(t, 60, 60)
	for _, s := range []string{"folder", "(https"} {
		x, y := cellOf(t, p, s, 0)
		h := p.View().Places.At(x, y)
		if got := Linked(h); got != "https://example.com/folder" {
			t.Errorf("%q goes to %q", s, got)
		}
		if got := p.Press(h, false); got != OnLine {
			t.Errorf("a press on it is %d", got)
		}
		p.Release()
		if len(p.items) != len(p.lines) {
			t.Error("the buttons are in the way of the second press")
		}
	}
	x, y := cellOf(t, p, "Guide", 0)
	if got := Linked(p.View().Places.At(x, y)); got != "" {
		t.Errorf("the title goes to %q", got)
	}
	if Linked(draw.Hit{}) != "" {
		t.Error("nothing goes somewhere")
	}
}
