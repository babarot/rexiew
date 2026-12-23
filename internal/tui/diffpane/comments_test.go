package diffpane

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// row is the last row of the diff with s in it: the new one of two.
func row(t testing.TB, c Content, s string) int {
	t.Helper()
	for i, r := range slices.Backward(c.Diff.Rows) {
		if strings.Contains(r.Text, s) {
			return i
		}
	}
	t.Fatalf("no line has %q", s)
	return -1
}

// on is a comment on the lines from one to another, by what is in them.
func on(t testing.TB, c Content, id, from, to, body string) Comment {
	t.Helper()
	m := Comment{ID: id, From: row(t, c, from), To: row(t, c, to), Text: body}
	a, b := c.Diff.Rows[m.From], c.Diff.Rows[m.To]
	where := fmt.Sprintf("%s:%d", c.Name, max(a.New, a.Old))
	if m.To > m.From {
		where += fmt.Sprintf("-%d", max(b.New, b.Old))
	}
	if a.New == 0 {
		where += " (removed)"
	}
	m.Where = text.Code(where)
	return m
}

func withComments(c Content, cs ...Comment) Content {
	c.Comments = cs
	return c
}

// reviewed is a cart with comments on it: on a deleted line, on several lines,
// and on one of those.
func reviewed(t testing.TB) Content {
	c := cart(t)
	stale := on(t, c, "c", "it.SKU == sku", "it.SKU == sku", "> if it.SKU == sku {\nCompare them without case. 大文字と小文字を区別しない比較にしてください。\n\nSee the other place.")
	stale.Stale = true
	return withComments(c,
		on(t, c, "a", "\t\tsum += it.Price", "\t\tsum += it.Price * it.Qty", "Qty can be 0 here. Skip such items."),
		on(t, c, "b", "for i, it := range", "return false", "Use slices.DeleteFunc here."),
		stale)
}

func splitView() config.Diff {
	s := settings()
	s.View = config.ViewSplit
	return s
}

// TestCommentScreens compares panes with comments with those in testdata.
func TestCommentScreens(t *testing.T) {
	long := "> どこから呼ばれますか\n" + strings.Repeat("This is a sentence that goes on for a while. ", 5) + "\n\n次の行です。"
	for _, tt := range []struct {
		name string
		do   func(*Pane)
	}{
		{"comments", func(p *Pane) { p.NextComment(); p.Down(1) }},
		{"comments-on", func(p *Pane) { p.ToComment("b") }},
		{"comments-delete", func(p *Pane) { p.ToComment("c"); p.AskDelete(text.Const("d")) }},
		{"comments-write", func(p *Pane) {
			p.ToComment("a")
			p.Down(1)
			p.Stretch()
			p.Down(2)
			c, _ := p.Chosen()
			p.Write(Comment{From: c.From, To: c.To, Where: text.Const("cart/cart.go:34-36")})
			p.Insert("Name it total, so it reads like what Total returns")
		}},
		{"comments-edit", func(p *Pane) {
			c := p.content.Comments[2]
			c.Text = long
			p.Write(c)
			p.Insert("!")
			p.Press(draw.Hit{Target: buttonTarget{what: cancelButton}}, false)
		}},
		{"comments-choose", func(p *Pane) { p.NextChange(); p.Stretch(); p.Down(3) }},
		{"comments-mouse", func(p *Pane) {
			y := slices.IndexFunc(p.View().Lines, func(l draw.Line) bool { return strings.Contains(l.Plain(), "func (c *Cart) Total()") })
			x := 4
			if p.split {
				x = 87
			}
			p.Press(p.View().Places.At(x, y), false)
			if p.narrow {
				p.Release()
				p.Press(draw.Hit{Target: buttonTarget{what: selectButton}}, false)
				p.Release()
				p.Press(p.View().Places.At(x, y+4), false)
			}
			p.Drag(y + 3)
			p.Release()
		}},
		{"comments-offer", func(p *Pane) { p.Press(draw.Hit{Target: rowTarget{row: p.cursor + 6}}, false); p.Release() }},
	} {
		for _, w := range []int{170, 124, 50} {
			t.Run(fmt.Sprintf("%s-%d", tt.name, w), func(t *testing.T) {
				s := settings()
				if w == 170 {
					s = splitView()
				}
				p := show(t, reviewed(t), s, w-2, 44)
				if w == 50 {
					p = show(t, reviewed(t), s, w, 44)
				}
				tt.do(p)
				golden(t, framed(t, p))
			})
		}
	}
}

// where is what the cursor is on in short: the comment, or the text of the
// line.
func where(p *Pane) string {
	c, _ := p.Cursor()
	switch {
	case c.Comment != "":
		return "box " + c.Comment
	case c.Folded > 0:
		return "fold"
	}
	r := p.content.Diff.Rows[c.Row]
	return strings.TrimSpace(map[bool]string{true: "- ", false: ""}[r.New == 0] + strings.TrimSpace(r.Text))
}

func wantAt(t *testing.T, p *Pane, after, want string) {
	t.Helper()
	if got := where(p); got != want {
		t.Errorf("after %s the cursor is on %q, want %q\n%s", after, got, want, strings.Join(screen(t, p), "\n"))
	}
}

// TestMoveOverBoxes has a box as one stop below its line.
func TestMoveOverBoxes(t *testing.T) {
	for _, s := range []config.Diff{settings(), splitView()} {
		p := show(t, reviewed(t), s, 168, 44)
		p.goTo(row(t, p.content, "it.Qty"))
		p.Down(1)
		wantAt(t, p, "down", "box a")
		p.Down(1)
		wantAt(t, p, "down from a box", "}")
		p.Down(-2)
		wantAt(t, p, "up over a box", "sum += it.Price * it.Qty")
		for _, want := range []string{"box a", "box c", "box b"} {
			if !p.NextComment() {
				t.Error("there is no next comment")
			}
			wantAt(t, p, "the next comment", want)
		}
		if p.NextComment() {
			t.Error("there is a comment after the last")
		}
		wantAt(t, p, "no next comment", "box b")
		for _, want := range []string{"box c", "box a"} {
			p.PrevComment()
			wantAt(t, p, "the comment before", want)
		}
		if p.PrevComment() {
			t.Error("there is a comment before the first")
		}
		// From a line, the box right below it is the next.
		p.goTo(row(t, p.content, "it.SKU == sku"))
		p.NextComment()
		wantAt(t, p, "the next comment from its line", "box c")
		p.NextChange()
		p.PrevChange()
		if c, _ := p.Cursor(); c.Comment != "" {
			t.Error("a change is a comment")
		}
	}
}

// TestHere is the comment a key is for: that of the box, else the first on the
// line.
func TestHere(t *testing.T) {
	p := show(t, reviewed(t), settings(), 122, 44)
	for s, want := range map[string]string{"it.Qty": "a", "return true": "b", "it.SKU == sku": "c", "sum := 0": ""} {
		p.goTo(row(t, p.content, s))
		if got, ok := p.Here(); got != want || ok != (want != "") {
			t.Errorf("on %q it is comment %q, want %q", s, got, want)
		}
	}
	p.ToComment("b")
	if got, _ := p.Here(); got != "b" {
		t.Errorf("on the box of b it is comment %q", got)
	}
	if _, ok := p.Chosen(); ok {
		t.Error("a new comment can be on a box")
	}
}

// TestAskDelete goes to the box first, so that one sees what is deleted.
func TestAskDelete(t *testing.T) {
	d := text.Const("d")
	p := show(t, reviewed(t), settings(), 122, 44)
	p.goTo(row(t, p.content, "return true"))
	if id, sure := p.AskDelete(d); id != "b" || sure {
		t.Errorf("asked for %q, %v", id, sure)
	}
	wantAt(t, p, "d", "box b")
	at(t, p, "edit · d again to delete")
	p.Down(-1) // any other key
	p.Down(1)
	if _, sure := p.AskDelete(d); sure {
		t.Error("another key did not end the wait")
	}
	if id, sure := p.AskDelete(d); id != "b" || !sure {
		t.Errorf("the second time gives %q, %v", id, sure)
	}
	y := at(t, p, "return false")
	p.SetComments(slices.DeleteFunc(slices.Clone(p.content.Comments), func(c Comment) bool { return c.ID == "b" }))
	wantAt(t, p, "deleting", "return false")
	if got := at(t, p, "return false"); got != y {
		t.Errorf("the line went from row %d to %d", y, got)
	}
	p.goTo(row(t, p.content, "sum := 0"))
	if id, _ := p.AskDelete(d); id != "" {
		t.Errorf("there is comment %q to delete on a line without", id)
	}
}

// TestWrite writes a comment and saves it, and no line moves when the box that
// was written in becomes that of the comment.
func TestWrite(t *testing.T) {
	for _, w := range []int{168, 122, 50} {
		s := settings()
		if w == 168 {
			s = splitView()
		}
		p := show(t, cart(t), s, w, 36)
		n := row(t, p.content, "sum := 0")
		y := at(t, p, "sum := 0")
		p.Write(Comment{From: n, To: n, Where: text.Const("cart.go:31")})
		if got := at(t, p, "sum := 0"); got != y {
			t.Errorf("%d wide: the line went from row %d to %d", w, y, got)
		}
		p.Down(3)
		p.Start()
		if p.NextComment() || p.Stretch() != NothingHere || p.Left() != Nothing {
			t.Error("a key for the diff does something while one writes")
		}
		wantAt(t, p, "a movement", "sum := 0")
		if p.Changed() {
			t.Error("an empty comment would be lost")
		}
		body := strings.Repeat("カートの中身を a word or two ", 9) + "\n\n> quoted\nend"
		p.Insert(body)
		before := screen(t, p)
		c, _ := p.Writing()
		if c.Text != body || !p.Changed() {
			t.Errorf("%q was written", c.Text)
		}
		c.ID = "new"
		p.Done([]Comment{c})
		after := screen(t, p)
		for i := range before {
			if b := strings.NewReplacer("save · cancel", "edit · delete", "edit · delete ─", "edit · delete ").Replace(before[i]); i != at(t, p, "cart.go:31") && strings.Trim(b, "─╯█│ ") != strings.Trim(after[i], "─╯█│ ") {
				t.Errorf("%d wide: row %d was %q and is %q", w, i, before[i], after[i])
			}
		}
		wantAt(t, p, "saving", "sum := 0")
		if _, ok := p.Writing(); ok || p.View().Cursor != nil {
			t.Error("the comment is still being written")
		}
	}
}

// TestTypeStays has the line in its place while the box gets higher, for as
// long as there is room below.
func TestTypeStays(t *testing.T) {
	p := show(t, cart(t), settings(), 122, 30)
	n := row(t, p.content, "return 0, ErrEmpty")
	p.Write(Comment{From: n, To: n, Where: text.Const("cart.go:29")})
	y := at(t, p, "return 0, ErrEmpty")
	for _, k := range []string{"shift+enter", "shift+enter", "shift+enter", "backspace", "up", "backspace", "ctrl+end"} {
		p.Key(k)
		if got := at(t, p, "return 0, ErrEmpty"); got != y {
			t.Errorf("after %s the line went from row %d to %d", k, y, got)
		}
	}
}

// TestEdit has the comment that is rewritten in the place it was in.
func TestEdit(t *testing.T) {
	p := show(t, reviewed(t), settings(), 122, 44)
	before := screen(t, p)
	p.Write(p.content.Comments[1])
	if p.Changed() {
		t.Error("nothing was written, and it is changed")
	}
	y := at(t, p, "╭─ edit · cart/cart.go:41-47 ")
	if !strings.Contains(before[y], "╭─ comment · cart/cart.go:41-47 ") {
		t.Errorf("the box is where %q was", before[y])
	}
	p.Key("backspace")
	c, _ := p.Writing()
	if c.ID != "b" || c.Text != "Use slices.DeleteFunc here" || !p.Changed() {
		t.Errorf("%+v is written", c)
	}
	p.Done(p.content.Comments)
	if got := screen(t, p); got[y] != before[y] {
		t.Errorf("after it was dropped there is %q", got[y])
	}
}

// TestTextCursor has the cursor of the terminal after what was written.
func TestTextCursor(t *testing.T) {
	for _, w := range []int{168, 122, 50} {
		s := settings()
		if w == 168 {
			s = splitView()
		}
		p := show(t, cart(t), s, w, 40)
		p.SetPen(draw.Pen{Widths: ansi.GraphemeWidth})
		n := row(t, p.content, "sum := 0")
		p.Write(Comment{From: n, To: n, Where: text.Const("cart.go:31")})
		left, room := 6, w-1-5-4
		if p.narrow {
			left, room = 2, w-1-4
		}
		for _, tt := range []struct {
			text string
			x, y int
		}{
			{"", 0, 0},
			{"abc", 3, 0},
			{"日本", 4, 0},
			{"👨\u200d👩\u200d👧\u200d👦e\u0301", 3, 0},
			{"a\n日", 2, 1},
			{strings.Repeat("x", room), room, 0},
			{strings.Repeat("x", room+1), 1, 1},
			{strings.Repeat("日", room/2+1), 2, 1},
		} {
			p.Key("ctrl+home")
			for range 9 {
				p.Key("ctrl+k")
			}
			p.Insert(tt.text)
			c, top := p.View().Cursor, at(t, p, "cart.go:31")+1
			if want := (draw.Point{X: left + tt.x, Y: top + tt.y}); c == nil || *c != want {
				t.Errorf("%d wide: after %q the cursor is at %v, want %v\n%s", w, tt.text, c, want, strings.Join(screen(t, p), "\n"))
			}
		}
	}
}

// TestPlaceWhileWriting has the row that one writes in stay where it is.
func TestPlaceWhileWriting(t *testing.T) {
	c := long(t)
	p := show(t, c, settings(), 122, 20)
	n := row(t, c, "eighty")
	p.Write(Comment{From: n, To: n, Where: text.Const("long.txt:80")})
	p.Insert("one\ntwo\nthree")
	p.Key("up")
	y := p.View().Cursor.Y
	want := func(after string, y int) {
		t.Helper()
		if c := p.View().Cursor; c == nil || c.Y != y {
			t.Errorf("after %s the cursor in the text is at %v, want row %d\n%s", after, c, y, strings.Join(screen(t, p), "\n"))
		}
		if w, _ := p.Writing(); w.Text != "one\ntwo\nthree" {
			t.Errorf("after %s the text is %q", after, w.Text)
		}
	}
	// The file is read again, with lines more above.
	more := file(t, "long.txt", numbered(100, nil), numbered(100, map[int]string{
		20: "line 20\nmore\nmore\n", 40: "forty\n", 78: "line 78\nmore\n", 80: "eighty\nmore\n"}))
	p.Show(more, p.Place())
	want("the file was read again", y)
	if w, _ := p.Writing(); w.To != row(t, more, "eighty") {
		t.Errorf("the comment is on row %d now, want %d", w.To, row(t, more, "eighty"))
	}
	p.SetSize(100, 20, false)
	want("another width", y)
	p.SetSize(50, 20, true)
	want("the narrow form", y)
	p.SetSize(122, 20, false)
	p.Show(Content{Note: Note{Head: text.Const("Reading")}}, p.Place())
	if p.View().Cursor != nil {
		t.Error("there is a cursor in a note")
	}
	at := p.Place()
	p.Show(cart(t), Place{})
	if w, ok := p.Writing(); !ok || w.Text != "one\ntwo\nthree" || p.View().Cursor != nil {
		t.Errorf("while another file is shown %q is written", w.Text)
	}
	p.Show(more, at)
	want("the file is back", y)
	// The box has room in a low pane, and the cursor stays in sight.
	for h := 20; h > 0; h-- {
		p.SetSize(122, h, false)
		if p.View().Cursor == nil {
			t.Fatalf("the cursor is not in sight in a pane %d high", h)
		}
		if h > 5 {
			if y := strings.Join(screen(t, p), "\n"); !strings.Contains(y, "save · cancel") || !strings.Contains(y, "╰") {
				t.Fatalf("the box is not all in sight in a pane %d high\n%s", h, y)
			}
		}
	}
	// What is written can be told where it is now.
	p.SetSize(122, 30, false)
	n = row(t, more, "forty")
	p.Relocate(Comment{From: n, To: n, Where: text.Const("long.txt:42"), Stale: true})
	if w, _ := p.Writing(); w.To != n || w.Text != "one\ntwo\nthree" {
		t.Errorf("%+v is written", w)
	}
	if got := strings.Join(screen(t, p), "\n"); !strings.Contains(got, "comment · long.txt:42 · stale ") {
		t.Errorf("the box is not told where it is:\n%s", got)
	}
}

// TestLinesPassEachOther rereads a file whose new line went above the deleted
// one, while a comment on both is written.
func TestLinesPassEachOther(t *testing.T) {
	const old = "a\nb\nc\nd\nold\nend\n"
	c := file(t, "a.txt", old, "a\nb\nc\nd\nnew\n1\n2\n3\n4\n5\nend\n")
	p := show(t, c, settings(), 80, 20)
	p.Write(Comment{From: 4, To: 5, Where: text.Const("a.txt:5")})
	p.Insert("both")
	p.Show(file(t, "a.txt", old, "new\n1\n2\n3\n4\n5\na\nb\nc\nd\nend\n"), p.Place())
	if w, _ := p.Writing(); w.From != 0 || w.To != 10 {
		t.Errorf("it is on rows %d to %d, want 0 to 10", w.From, w.To)
	}
	at(t, p, "│ both")
	if p.View().Cursor == nil {
		t.Error("there is no cursor in the text")
	}
}

// TestWriteOne keeps what is being written when another is asked for.
func TestWriteOne(t *testing.T) {
	p := show(t, cart(t), settings(), 100, 30)
	if !p.Write(Comment{Where: text.Const("a")}) {
		t.Error("it cannot be written")
	}
	p.Insert("first")
	p.Show(file(t, "b.txt", "a\n", "b\n"), Place{})
	if p.Write(Comment{Where: text.Const("b")}) {
		t.Error("a second one can be written")
	}
	if c, ok := p.Writing(); !ok || c.Text != "first" {
		t.Errorf("%q is being written, want the first", c.Text)
	}
}

// TestFolded tells the rows that are folded away.
func TestFolded(t *testing.T) {
	p := show(t, cart(t), settings(), 100, 30)
	if !p.Folded(0) || p.Folded(row(t, p.content, "sum := 0")) {
		t.Error("only the rows far from a change are folded away")
	}
}

// TestLongText scrolls in the box, whose buttons stay in sight.
func TestLongText(t *testing.T) {
	for _, w := range []int{122, 50} {
		p := show(t, cart(t), settings(), w, 16)
		n := row(t, p.content, "sum := 0")
		p.Write(Comment{From: n, To: n, Where: text.Const("cart.go:31")})
		p.Insert(strings.TrimSuffix(numbered(40, nil), "\n"))
		got := strings.Join(screen(t, p), "\n")
		for _, s := range []string{"sum := 0", "cart.go:31 · ↑ 27 ↓ 0 ", "│ line 28 ", "│ line 40 ", "save · cancel"} {
			if !strings.Contains(got, s) {
				t.Errorf("%d wide: %q is not in sight\n%s", w, s, got)
			}
		}
		p.Key("ctrl+home")
		at(t, p, "cart.go:31 · ↑ 0 ↓ 27 ")
		at(t, p, "│ line 1 ")
		// Saved, it is as high as it is, and pages go through it.
		c, _ := p.Writing()
		c.ID = "long"
		p.Done([]Comment{c})
		p.NextComment()
		at(t, p, "╭─ comment")
		seen := map[string]bool{}
		for range 9 {
			for _, l := range screen(t, p) {
				seen[strings.Trim(l, "▎│█↑↓ ")] = true
			}
			p.Page(1)
		}
		for i := range 40 {
			if !seen[fmt.Sprintf("line %d", i+1)] {
				t.Errorf("%d wide: line %d of the comment was not in sight", w, i+1)
			}
		}
	}
}

// pressOn presses the last s in sight at its first character.
func pressOn(t testing.TB, p *Pane, s string, soon bool) Pressed {
	t.Helper()
	for y, l := range slices.Backward(screen(t, p)) {
		if i := strings.LastIndex(l, s); i >= 0 {
			return p.Press(p.View().Places.At(p.pen.Width(text.Code(l[:i])), y), soon)
		}
	}
	t.Fatalf("%q is not in sight\n%s", s, strings.Join(screen(t, p), "\n"))
	return OnNothing
}

func TestPressLine(t *testing.T) {
	p := show(t, cart(t), settings(), 122, 24)
	p.Scroll(3)
	y := at(t, p, "sum := 0")
	if got := pressOn(t, p, "sum := 0", false); got != OnLine {
		t.Errorf("a press on a line is %d", got)
	}
	if got := screen(t, p); strings.Contains(strings.Join(got, "\n"), "+ comment") {
		t.Error("the button is there before the release")
	}
	p.Release()
	if at(t, p, "+ comment") != y+1 || at(t, p, "sum := 0") != y {
		t.Errorf("the button is not below the line\n%s", strings.Join(screen(t, p), "\n"))
	}
	// Another line: it stays under the mouse, though the button is gone.
	below := at(t, p, "return sum, nil")
	pressOn(t, p, "return sum, nil", false)
	if got := at(t, p, "return sum, nil"); got != below {
		t.Errorf("the line that was pressed went from row %d to %d", below, got)
	}
	p.Release()
	if got := pressOn(t, p, "+ comment", false); got != Comments {
		t.Errorf("the button is %d", got)
	}
	if c, ok := p.Chosen(); !ok || c.From != row(t, p.content, "return sum, nil") || c.To != c.From {
		t.Errorf("it is for %+v", c)
	}
	p.Release()
	pressOn(t, p, "sum := 0", false)
	p.Release()
	if got := pressOn(t, p, "sum := 0", true); got != Comments {
		t.Errorf("a double click is %d", got)
	}
	pressOn(t, p, "sum := 0", false)
	p.Release()
	p.Down(1)
	if strings.Contains(strings.Join(screen(t, p), "\n"), "+ comment") {
		t.Error("the button is there after a key")
	}
	// A double click on a fold opens it and no more.
	p.Start()
	if got := pressOn(t, p, "⋯ 22", false); got != OnFold {
		t.Errorf("a press on a fold is %d", got)
	}
	p.Release()
	if got := p.Press(p.View().Places.At(30, 0), true); got != OnLine {
		t.Errorf("the second press on a fold is %d", got)
	}
	p.Release()
	if strings.Contains(strings.Join(screen(t, p), "\n"), "+ comment") {
		t.Error("a double click on a fold offers to comment")
	}
}

// TestOfferInSight scrolls when the button would be below the pane.
func TestOfferInSight(t *testing.T) {
	p := show(t, cart(t), settings(), 122, 12)
	p.Press(p.View().Places.At(30, 11), false)
	top := p.top
	p.Release()
	if l := screen(t, p)[11]; !strings.Contains(l, "+ comment") || p.top != top+1 {
		t.Errorf("the last row is %q, and it scrolled from %d to %d", l, top, p.top)
	}
}

func TestPressBox(t *testing.T) {
	p := show(t, reviewed(t), settings(), 122, 44)
	for _, tt := range []struct {
		s, at string
		want  Pressed
	}{
		{"Use slices.DeleteFunc", "box b", OnBox},
		{"Compare them", "box c", OnBox},
		{"╭─ comment · cart/cart.go:42", "box c", Edits}, // it was on it
		{"Qty can be", "box a", OnBox},
		{"edit · delete", "box b", Edits},
		{"delete ─╮", "box b", Waits},
		{"click again to delete", "box b", Deletes},
		{"delete ─╮", "box b", Waits},
		{"Compare them", "box c", OnBox}, // it ends the wait
		{"delete ─╮", "box b", Waits},
		{"sum := 0", "sum := 0", OnLine},
	} {
		if got := pressOn(t, p, tt.s, false); got != tt.want {
			t.Errorf("a press on %q is %d, want %d", tt.s, got, tt.want)
		}
		wantAt(t, p, "a press on "+tt.s, tt.at)
	}
	pressOn(t, p, "delete ─╮", false)
	p.EndWait()
	if strings.Contains(strings.Join(screen(t, p), "\n"), "again") {
		t.Error("the button still waits")
	}
}

func TestPressWhileWriting(t *testing.T) {
	for _, w := range []int{122, 50} {
		p := show(t, reviewed(t), settings(), w, 60)
		p.Write(p.content.Comments[2])
		if got := pressOn(t, p, "them without", false); got != OnText {
			t.Errorf("a press on the text is %d", got)
		}
		p.Insert("|")
		if c, _ := p.Writing(); !strings.Contains(c.Text, "Compare |them") {
			t.Errorf("the cursor was not put there: %q", c.Text)
		}
		for _, tt := range []struct {
			s    string
			want Pressed
		}{
			{"╭─ edit", OnText},
			{"save · ", Saves},
			{"cancel", Waits},
			{"click again to drop", Cancels},
			{"sum := 0", Leaves},
			{"Use slices", Leaves},
			{"edit · delete", Leaves},
		} {
			if got := pressOn(t, p, tt.s, false); got != tt.want {
				t.Errorf("a press on %q is %d, want %d", tt.s, got, tt.want)
			}
		}
		if p.Press(draw.Hit{}, false) != Leaves {
			t.Error("a press on nothing stays")
		}
		p.Done(p.content.Comments)
		p.Write(p.content.Comments[2])
		if got := pressOn(t, p, "cancel", false); got != Cancels {
			t.Errorf("with nothing changed, cancel is %d", got)
		}
	}
}

// chosen is the lines chosen, in the words of the first and the last.
func chosen(p *Pane) string {
	c, ok := p.Chosen()
	if !ok || c.How == ByCursor {
		return ""
	}
	rows := p.content.Diff.Rows
	return fmt.Sprintf("%s to %s, %d", strings.TrimSpace(rows[c.From].Text), strings.TrimSpace(rows[c.To].Text), c.Lines)
}

func wantChosen(t *testing.T, p *Pane, after, want string) {
	t.Helper()
	if got := chosen(p); got != want {
		t.Errorf("after %s %q is chosen, want %q", after, got, want)
	}
}

func TestStretch(t *testing.T) {
	p := show(t, long(t), settings(), 122, 40)
	p.goTo(row(t, p.content, "line 38"))
	if p.Stretch() != Choosing {
		t.Error("no line is chosen")
	}
	wantChosen(t, p, "v", "line 38 to line 38, 1")
	p.Down(1)
	wantChosen(t, p, "down", "line 38 to line 39, 2")
	p.Down(-2)
	wantChosen(t, p, "up", "line 37 to line 38, 2")
	p.Start() // a fold at an end is not in it
	wantChosen(t, p, "going to a fold", "line 37 to line 38, 2")
	p.End() // and one between is, but not its lines
	wantChosen(t, p, "going to the end", "line 38 to line 83, 16")
	if p.Stretch() != Dropped || chosen(p) != "" {
		t.Error("the second time does not end it")
	}
	p.Start()
	if p.Stretch() != NothingHere || p.Add() != NothingHere {
		t.Error("a fold is chosen")
	}
	if p.ClearChoice() {
		t.Error("there was something to clear")
	}
}

func TestAdd(t *testing.T) {
	p := show(t, long(t), settings(), 122, 40)
	p.goTo(row(t, p.content, "line 37"))
	p.Add()
	p.Add()
	wantChosen(t, p, "adding two", "line 37 to line 38, 2")
	wantAt(t, p, "adding", "line 39")
	p.Down(3)
	wantChosen(t, p, "moving on", "line 37 to line 38, 2")
	p.Add()
	wantChosen(t, p, "adding one below", "line 37 to line 41, 6")
	p.goTo(row(t, p.content, "line 37"))
	p.Add()
	wantChosen(t, p, "taking the first out", "line 38 to line 41, 5")
	p.Down(3) // on the new line of the change
	p.Add()
	wantChosen(t, p, "taking one out in the middle", "line 38 to line 40, 3")
	p.Stretch() // goes on from the first
	wantChosen(t, p, "v", "line 38 to line 41, 5")
	p.ClearChoice()
	p.goTo(row(t, p.content, "line 38"))
	p.Add()
	p.Down(-1)
	if p.Add() != Dropped || chosen(p) != "" {
		t.Error("the last line was not taken out")
	}
}

// TestChooseOverBoxes goes from line to line.
func TestChooseOverBoxes(t *testing.T) {
	p := show(t, reviewed(t), settings(), 122, 44)
	p.ToComment("a")
	p.Stretch()
	p.Down(1)
	wantAt(t, p, "down", "}")
	wantChosen(t, p, "starting on a box", "sum += it.Price * it.Qty to }, 2")
}

func TestSplitChoice(t *testing.T) {
	c := file(t, "a", "same\none\ntwo\nthree\nend\n", "same\n1\n2\n3\nend\n")
	p := show(t, c, splitView(), 168, 20)
	p.goTo(row(t, c, "1"))
	p.Add()
	p.Add()
	wantChosen(t, p, "adding two on the new side", "1 to 2, 2")
	// A range over both sides has its box below all it is on.
	p.ClearChoice()
	m := on(t, c, "x", "three", "2", "both")
	p.SetComments([]Comment{m})
	got := screen(t, p)
	i := at(t, p, "both")
	if !strings.Contains(got[i-2], "three") || !strings.HasPrefix(got[i-2], "▎╰") || !strings.HasPrefix(got[i-4], " ╭") {
		t.Errorf("the range is not beside its lines:\n%s", strings.Join(got, "\n"))
	}
}

func TestDrag(t *testing.T) {
	p := show(t, cart(t), settings(), 122, 30)
	from := at(t, p, "sum := 0")
	p.Press(p.View().Places.At(5, from), false)
	if p.Drag(from) || chosen(p) != "" {
		t.Error("the mouse did not leave the line, and it is chosen")
	}
	p.Drag(from - 1)
	wantChosen(t, p, "dragging up", "} to sum := 0, 2")
	p.Drag(from + 3)
	wantChosen(t, p, "dragging down", "sum := 0 to sum += it.Price * it.Qty, 4")
	p.Release()
	if got := at(t, p, "+ comment on 4 lines    clear"); got != from+4 {
		t.Errorf("the buttons are in row %d, want %d", got, from+4)
	}
	if got := pressOn(t, p, "+ comment on", false); got != Comments {
		t.Errorf("the button is %d", got)
	}
	wantChosen(t, p, "that press", "sum := 0 to sum += it.Price * it.Qty, 4")
	if got := pressOn(t, p, "clear", false); got != Cleared || chosen(p) != "" {
		t.Errorf("the button to clear is %d", got)
	}

	// Past the edge it goes on while it is asked to.
	p.Press(p.View().Places.At(5, from), false)
	for n := 0; p.Drag(p.height + 2); n++ {
		if n > 100 {
			t.Fatal("it goes on without end")
		}
	}
	// The fold at the end is not in it.
	if c, _ := p.Chosen(); p.top != p.total()-p.height || c.To != p.folds[len(p.folds)-1].start-1 {
		t.Errorf("below the pane %q is chosen, with %d of %d rows above", chosen(p), p.top, p.total())
	}
	p.Release()

	// On the code it chooses nothing.
	p.Start()
	p.Press(p.View().Places.At(30, 4), false)
	p.Drag(8)
	if chosen(p) != "" {
		t.Error("lines are chosen from the code")
	}
}

// TestDragSide stays on the side it began on.
func TestDragSide(t *testing.T) {
	p := show(t, file(t, "a", "one\ntwo\nthree\n", "1\n2\n3\n"), splitView(), 168, 20)
	p.Press(p.View().Places.At(3, 0), false)
	p.Drag(2)
	wantChosen(t, p, "dragging on the old side", "one to three, 3")
	p.Press(p.View().Places.At(86, 0), false)
	p.Drag(1)
	wantChosen(t, p, "dragging on the new side", "1 to 2, 2")
}

// TestTap chooses lines with a finger.
func TestTap(t *testing.T) {
	p := show(t, cart(t), settings(), 50, 40)
	pressOn(t, p, "sum := 0", false)
	p.Drag(at(t, p, "sum := 0") + 3)
	if chosen(p) != "" {
		t.Error("a finger that drags chooses")
	}
	p.Release()
	y := at(t, p, "+ select")
	// The blanks beside a button are a part of it.
	i := p.pen.Width(text.Code(strings.SplitAfter(screen(t, p)[y], "+ select")[0]))
	if got := p.Press(p.View().Places.At(i+3, y), false); got != OnLine {
		t.Errorf("the button is %d", got)
	}
	p.Release()
	at(t, p, "+ comment on 1 line    clear   tap the end")
	pressOn(t, p, "return 0, ErrEmpty", false)
	p.Release()
	wantChosen(t, p, "a tap above", "return 0, ErrEmpty to sum := 0, 3")
	pressOn(t, p, "sum += it.Price * it.Qty", false)
	p.Release()
	wantChosen(t, p, "a tap below", "sum := 0 to sum += it.Price * it.Qty, 4")
}

// TestCommentsAndFolds has every comment in sight.
func TestCommentsAndFolds(t *testing.T) {
	c := long(t)
	p := show(t, withComments(c, on(t, c, "x", "line 60", "line 60", "here")), settings(), 122, 80)
	at(t, p, "here")
	p.goTo(row(t, c, "line 55"))
	if p.CloseFold() != Held || p.Left() != Held {
		t.Error("the lines of a comment were folded")
	}
	p.SetComments(nil)
	at(t, p, "line 60") // nothing moves when it is gone
	if p.CloseFold() != Went {
		t.Error("the lines are still held")
	}
	// A comment given later opens them too.
	p.SetComments([]Comment{on(t, c, "x", "line 60", "line 60", "here")})
	at(t, p, "here")

	// One that is around a fold leaves it closed, with its line beside it.
	p = show(t, withComments(c, on(t, c, "x", "line 42", "line 77", "here")), settings(), 122, 60)
	if got := screen(t, p)[at(t, p, "⋯ 33")]; !strings.HasPrefix(got, " │") {
		t.Errorf("the fold in a range is %q", got)
	}
	// Lines being chosen are not when they are folded away.
	p.goTo(row(t, c, "line 42"))
	p.Start()
	p.OpenFold()
	p.Stretch()
	p.Down(2)
	if p.CloseFold() != Went || chosen(p) != "" {
		t.Errorf("%q is chosen in a fold", chosen(p))
	}
}

// TestChoiceStays has the same lines chosen when the file is read again, and
// none in another file.
func TestChoiceStays(t *testing.T) {
	p := show(t, long(t), settings(), 122, 40)
	p.goTo(row(t, p.content, "line 38"))
	p.Stretch()
	p.Down(1)
	again := file(t, "long.txt", numbered(100, nil), numbered(100, map[int]string{20: "line 20\nmore\n", 40: "forty\n", 80: "eighty\nmore\n"}))
	p.Show(again, p.Place())
	wantChosen(t, p, "reading the file again", "line 38 to line 39, 2")
	p.Show(cart(t), Place{})
	if chosen(p) != "" {
		t.Errorf("%q is chosen in another file", chosen(p))
	}
}

// TestSides reaches the old side of a changed line by keys.
func TestSides(t *testing.T) {
	s := splitView()
	p := show(t, cart(t), s, 168, 40)
	p.goTo(row(t, p.content, "it.Qty"))
	step := func(name string, got, want Step, on string) {
		t.Helper()
		if got != want {
			t.Errorf("%s is %d, want %d", name, got, want)
		}
		wantAt(t, p, name, on)
	}
	step("left", p.Left(), Went, "- sum += it.Price")
	step("left again", p.Left(), Nothing, "- sum += it.Price")
	if c, ok := p.Chosen(); !ok || p.content.Diff.Rows[c.From].Kind != diff.Deleted {
		t.Errorf("a comment would be on %+v", c)
	}
	step("right", p.Right(), Went, "sum += it.Price * it.Qty")
	step("right again", p.Right(), Nothing, "sum += it.Price * it.Qty")
	p.Left()
	p.Down(-1)
	wantAt(t, p, "up from the old side", "for _, it := range c.items {")
	p.Down(1)
	wantAt(t, p, "down", "sum += it.Price * it.Qty")
	p.goTo(row(t, p.content, "sum := 0"))
	step("left on a line that is the same", p.Left(), Nothing, "sum := 0")

	// When lines do not wrap it scrolls back first.
	s.Wrap = false
	p.SetSettings(s)
	p.goTo(row(t, p.content, "it.Qty"))
	step("right without wrapping", p.Right(), Went, "sum += it.Price * it.Qty")
	if p.across == 0 {
		t.Error("it did not scroll")
	}
	step("left when scrolled", p.Left(), Went, "sum += it.Price * it.Qty")
	step("left at the start", p.Left(), Went, "- sum += it.Price")
	step("right from the old side", p.Right(), Went, "sum += it.Price * it.Qty")
	if p.across != 0 {
		t.Error("it scrolled too")
	}
}

// TestLongWhere cuts the name of the file, and not the lines nor the buttons.
func TestLongWhere(t *testing.T) {
	c := cart(t)
	m := on(t, c, "x", "sum := 0", "sum := 0", "here")
	m.Where, m.Stale = text.Code(strings.Repeat("directory/", 30)+"cart.go:31"), true
	for w, want := range map[int]string{122: "cart.go:31 · stale ─ edit · delete ─╮", 50: "cart.go:31 · stale ──╮"} {
		p := show(t, withComments(c, m), settings(), w, 40)
		if l := screen(t, p)[at(t, p, "stale")]; !strings.Contains(l, "comment · …") || !strings.Contains(l, want) {
			t.Errorf("%d wide the box begins with %q", w, l)
		}
	}
}
