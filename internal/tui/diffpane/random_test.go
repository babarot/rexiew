package diffpane

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/babarot/rexiew/internal/config"
	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/field"
	"github.com/babarot/rexiew/internal/tui/panetest"
)

var pieces = []string{"a", "foo", " ", "  ", "(", ", ", "\t", "日本", "e\u0301", "\u0301", "\u200d", "\ufe0f", "👩\u200d💻", "👨\u200d👩\u200d👧\u200d👦",
	"🇯🇵", "🇯", "\u202e", "\x1b[31m", "\r", "\x00", "\xff", "\xe3\x81", "\u0e33", "स्ते", "\u0d4e", "#\ufe0f\u20e3", "\u00ad", "\u200b", "}", "return x"}

func madeUpText(pick panetest.Pick, lines int) string {
	var b strings.Builder
	for range pick(lines) {
		// Many lines alike, so that some are in both versions.
		for range pick(3) {
			b.WriteString(pieces[pick(len(pieces))])
		}
		if pick(30) == 0 {
			b.WriteString(strings.Repeat(pieces[pick(len(pieces))], pick(900)))
		}
		b.WriteString([]string{"\n", "\n", "\n", "\r\n"}[pick(4)])
	}
	s := b.String()
	if pick(4) == 0 {
		s = strings.TrimSuffix(s, "\n")
	}
	return s
}

func madeUpSyntax(pick panetest.Pick, lines int) highlight.Lines {
	out := make(highlight.Lines, pick(lines+1))
	for i := range out {
		at := 0
		for range pick(3) {
			start := at + pick(5)
			at = start + 1 + pick(5)
			out[i] = append(out[i], highlight.Span{Start: start, End: at, Kind: highlight.Kind(1 + pick(5))})
		}
	}
	return out
}

// madeUpComments are comments on lines anywhere, with some of a few names, so
// that some are there again in the next content.
func madeUpComments(pick panetest.Pick, c Content) []Comment {
	n := len(c.Diff.Rows)
	if n == 0 {
		return nil
	}
	var out []Comment
	for i := range 1 + pick(6) {
		if pick(2) == 0 {
			continue
		}
		from := pick(n)
		var body strings.Builder
		for range pick(9) {
			body.WriteString(pieces[pick(len(pieces))])
			if pick(4) == 0 {
				body.WriteString("\n")
			}
		}
		out = append(out, Comment{ID: string(rune('a' + i)), From: from, To: min(from+pick(9), n-1), Stale: pick(3) == 0,
			Where: text.Code(strings.Repeat("dir/", pick(30)) + "a.go:1"), Text: body.String()})
		if c := &out[len(out)-1]; pick(3) == 0 {
			c.Stale, c.Sent = false, &Sent{At: text.Const("14:20"), Change: text.Code(pieces[pick(len(pieces))]), Weight: Weight(pick(3)),
				First: text.Clean(pieces[pick(len(pieces))]).Line(), Was: strings.Repeat("> "+pieces[pick(len(pieces))]+"\n", pick(3))}
			for range pick(3) {
				c.Sent.Replies = append(c.Sent.Replies, Reply{At: text.Const("14:23"), Text: strings.Repeat(pieces[pick(len(pieces))]+"\n", pick(30))})
			}
		}
	}
	return out
}

// answer does what the program does for a press.
func answer(t *testing.T, p *Pane, h draw.Hit, soon bool, pick panetest.Pick) {
	t.Helper()
	cs := p.content.Comments
	got := p.Press(h, soon)
	if got == Leaves {
		if p.draft == nil {
			t.Fatal("nothing is being written to leave")
		}
		finish(p, pick(2) == 0)
		if got = p.Press(h, soon); got == Leaves {
			t.Fatal("there is something to leave again")
		}
		cs = p.content.Comments
	}
	switch got {
	case Comments:
		c, ok := p.Chosen()
		if !ok {
			t.Fatal("a comment is asked for, on nothing")
		}
		p.Write(Comment{From: c.From, To: c.To, Where: text.Const("a.go:1")})
	case Edits, Deletes:
		id, ok := p.Here()
		if !ok {
			t.Fatal("there is no comment here")
		}
		i := slices.IndexFunc(cs, func(c Comment) bool { return c.ID == id })
		if got == Edits {
			p.Write(cs[i])
			return
		}
		p.SetComments(slices.Delete(slices.Clone(cs), i, i+1))
	case Dismisses:
		id, ok := p.OnSent()
		if !ok {
			t.Fatal("there is no comment that was sent to dismiss")
		}
		p.SetComments(slices.DeleteFunc(slices.Clone(cs), func(c Comment) bool { return c.ID == id }))
	case Saves, Cancels:
		finish(p, got == Saves)
	}
}

// finish ends the writing of a comment, and keeps it or not.
func finish(p *Pane, keep bool) {
	c, _ := p.Writing()
	cs := slices.Clone(p.content.Comments)
	if keep && p.writing() != nil {
		if i := slices.IndexFunc(cs, func(o Comment) bool { return o.ID == c.ID }); i >= 0 {
			cs[i] = c
		} else {
			c.ID = fmt.Sprint("new", len(cs))
			cs = append(cs, c)
		}
	}
	p.Done(cs)
}

// comments does something that has to do with comments.
func comments(t *testing.T, p *Pane, pick panetest.Pick) (moved bool) {
	switch pick(20) {
	case 18, 19:
		p.Toggle()
	case 0:
		p.Stretch()
	case 1, 2:
		p.Add()
	case 3:
		p.ClearChoice()
	case 4, 5:
		moved = p.NextComment()
	case 6:
		moved = p.PrevComment()
	case 7:
		cs := p.content.Comments
		if id, sure := p.AskDelete(text.Const("d")); sure {
			p.SetComments(slices.DeleteFunc(slices.Clone(cs), func(c Comment) bool { return c.ID == id }))
		} else {
			moved = id != ""
		}
	case 8:
		p.Dismiss()
	case 9:
		looks := inverted(p)
		s, lost := released(p)
		if lost && s != "" || s != "" && p.narrow || strings.ContainsAny(s, "\x1b\u202e\r") {
			t.Fatalf("a release copies %q, lost %v, narrow %v", s, lost, p.narrow)
		}
		if strings.TrimSpace(looks) != "" && s == "" {
			t.Fatalf("%q looked chosen, and nothing is copied", looks)
		}
	case 10, 16:
		p.Drag(pick(p.width+6)-3, pick(p.height+6)-3)
	case 17:
		p.Sideways(pick(5) - 2)
	case 11:
		if c, ok := p.Chosen(); ok && p.free() {
			p.Write(Comment{From: c.From, To: c.To, Where: text.Const("a.go:1")})
			return true
		}
	case 13:
		if p.draft != nil {
			finish(p, pick(2) == 0)
		}
	default:
		if p.draft == nil {
			return false
		}
		if pick(2) == 0 {
			p.Insert(strings.Repeat(pieces[pick(len(pieces))]+"\n", pick(4)))
		} else {
			keys := field.Keys()
			p.Key(keys[pick(len(keys))].Keys[0])
		}
		return p.writing() != nil
	}
	return moved
}

// resize gives the pane another size. The program ends a drag first, and on a
// narrow screen no text can be chosen.
func resize(p *Pane, w, h int, narrow bool) {
	if narrow {
		released(p)
	}
	p.SetSize(w, h, narrow)
}

// found does something that has to do with searching.
func found(p *Pane, pick panetest.Pick) (moved bool) {
	switch pick(8) {
	case 0:
		p.EndFind()
	case 1:
		p.StartFind()
	case 2, 3:
		p.Find(strings.Repeat(pieces[pick(len(pieces))], pick(3)))
		return p.free()
	case 4, 5:
		p.NextFound(1 - 2*pick(2))
		_, n := p.Found()
		return n > 0 && p.free()
	case 6:
		return p.ToLine(pick(70))
	case 7:
		p.LineNow()
	}
	return false
}

// exercise does things at random to a pane with random text, and checks after
// each that what it draws is whole, and that its places agree with it.
func exercise(t *testing.T, pick panetest.Pick, steps int) {
	content := func(old string) (Content, string) {
		now := madeUpText(pick, 60)
		if pick(3) > 0 && old != "" { // mostly the old one with something in it
			ls := strings.SplitAfter(old, "\n")
			i := pick(len(ls))
			now = strings.Join(ls[:i], "") + madeUpText(pick, 5) + strings.Join(ls[min(i+pick(4), len(ls)):], "")
		}
		c := file(t, "a", old, now)
		from, to := madeUpSyntax(pick, 60), madeUpSyntax(pick, 60)
		c.Colors = func(r diff.Row) []highlight.Span {
			if r.New == 0 {
				return from.At(r.Old)
			}
			return to.At(r.New)
		}
		c.Comments = madeUpComments(pick, c)
		return c, old
	}
	p := New(panetest.Mocha(t), settings())
	c, old := content(madeUpText(pick, 60))
	p.Show(c, Place{})
	var places []Place
	var before []Content
	for range steps {
		moved := false
		switch pick(34) {
		case 20, 21, 22, 23, 24, 25, 26, 27:
			moved = comments(t, p, pick)
		case 28, 29, 30, 31:
			moved = found(p, pick)
		case 32: // alone again
			p.SetAround(Around{})
			p.Scroll(0)
		case 33:
			covered := pick(3)
			p.SetAround(Around{Above: covered + pick(60), Below: pick(60), Covered: covered, Idle: pick(4) == 0})
			p.Scroll(0)
		case 0:
			resize(p, pick(200), pick(40), pick(3) == 0)
		case 1:
			resize(p, pick(20), pick(6), pick(3) == 0)
		case 2:
			view := []string{config.ViewUnified, config.ViewSplit}[pick(2)]
			p.SetSettings(config.Diff{View: view, Wrap: pick(2) == 0, Signs: pick(2) == 0, ScrollOff: pick(9)})
		case 3:
			p.SetPen(draw.Pen{Widths: ansi.Method(pick(2))})
		case 4, 5:
			c, old = content(old)
			p.Show(c, p.Place())
		case 6:
			before, places = append(before, p.content), append(places, p.Place())
			i := pick(len(places))
			p.Show(before[i], places[i])
		case 7:
			p.Scroll(pick(60) - 30)
		case 8, 9, 10:
			hits := sees(p).Places
			if len(hits) > 0 {
				at := hits[pick(len(hits))]
				h := hits.At(at.X+pick(max(at.W, 1)), at.Y+pick(max(at.H, 1)))
				y := at.Y
				wasTop, wasTotal, writing := p.top, p.total(), p.draft != nil
				answer(t, p, h, pick(3) == 0, pick)
				r, ok := h.Target.(rowTarget)
				// It can only move where the file has no more rows below.
				if ok && !writing && h.Target == at.Target && r.first == 0 && p.around == (Around{}) && p.top < p.total()-p.height && p.top > 0 && wasTop > 0 && wasTop < wasTotal-p.height {
					if now := p.tops[p.itemOf[r.row]] - p.top; now != y && p.mouse.last == r.row && p.mouse.clicked {
						t.Fatalf("the line that was pressed went from row %d to %d", y, now)
					}
				}
			}
		case 11:
			p.Right()
		case 12:
			p.Left()
		default:
			moved = true
			switch pick(9) {
			case 0:
				p.Down(pick(9) - 4)
			case 1:
				p.Page(1 - 2*pick(2))
			case 2:
				p.HalfPage(1 - 2*pick(2))
			case 3:
				p.Start()
			case 4:
				p.End()
			case 5:
				moved = p.NextChange()
			case 6:
				moved = p.PrevChange()
			case 7:
				moved = p.OpenFold()
			case 8:
				moved = p.CloseFold() == Went
			}
			moved = moved && p.free()
		}
		check(t, p, moved)
	}
}

// sees is what of a pane is on the screen, among others too.
func sees(p *Pane) View {
	if p.around == (Around{}) {
		return p.View()
	}
	v := View{Lines: make([]draw.Line, p.height)}
	for y := range v.Lines {
		v.Lines[y] = draw.Blank(p.width, p.theme.Plain.Ground)
	}
	from := max(p.top, 0)
	in, at := p.Part(from, p.top+p.height-from), from-p.top
	for y, l := range in.Lines {
		v.Lines[at+y] = draw.Join(l, draw.Blank(1, p.theme.Plain.Ground))
	}
	v.Places = in.Places.Move(0, at)
	if in.Cursor != nil {
		v.Cursor = &draw.Point{X: in.Cursor.X, Y: at + in.Cursor.Y}
	}
	return v
}

// checkPart draws the file in two parts, which are to be the whole of it.
func checkPart(t *testing.T, p *Pane) {
	t.Helper()
	all, cut := p.Part(0, p.Rows()), (p.Rows()+1)/2
	if p.width > 0 && len(all.Lines) != p.Rows() {
		t.Fatalf("%d rows are drawn, and there are %d", len(all.Lines), p.Rows())
	}
	parts := append(p.Part(0, cut).Lines, p.Part(cut, p.Rows()).Lines...)
	for y, l := range all.Lines {
		if l.Width() != p.width-1 || l.String() != parts[y].String() {
			t.Fatalf("row %d of a part is %q, and %q of the whole", y, parts[y].Plain(), l.Plain())
		}
	}
}

func check(t *testing.T, p *Pane, moved bool) {
	t.Helper()
	if p.around == (Around{}) {
		screen(t, p)
	}
	checkPart(t, p)
	v := sees(p)
	lines := make([]string, len(v.Lines))
	for i, l := range v.Lines {
		lines[i] = l.Plain()
	}
	for i, l := range v.Lines {
		if strings.ContainsFunc(ansi.Strip(l.String()), func(r rune) bool { return r < ' ' || r == 0x7f || r == 0x202e }) {
			t.Fatalf("line %d has a character that is not to be drawn: %q", i, l)
		}
	}
	for _, pl := range v.Places {
		if pl.X < 0 || pl.Y < 0 || pl.W < 0 || pl.H <= 0 || pl.X+pl.W > p.width || pl.Y+pl.H > p.height {
			t.Fatalf("%+v is outside of a pane of %d by %d", pl, p.width, p.height)
		}
	}
	if !p.hasLines() || p.height == 0 {
		return
	}
	if p.top < p.lowest() || p.top > p.highest() {
		t.Fatalf("the top is %d of %d rows, %d in sight", p.top, p.total(), p.height)
	}
	if want := max(min(p.total(), p.top+p.height)-max(p.top, 0), 0); p.width > 30 {
		rows := 0
		for _, pl := range v.Places {
			switch t := pl.Target.(type) {
			case rowTarget:
				if pl.X == 0 && !t.numbers {
					rows += pl.H
				}
			case boxTarget:
				rows += pl.H
			}
		}
		for i := range p.items {
			if p.items[i].kind == offerItem && p.tops[i] >= max(p.top, 0) && p.tops[i] < p.top+p.height {
				rows++
			}
		}
		if rows != want {
			t.Fatalf("%d of %d rows can be pressed", rows, want)
		}
	}
	if it := p.items[p.itemOf[p.cursor]]; it.kind == foldItem && int(it.a) != p.cursor {
		t.Fatalf("the cursor is on row %d, inside of a fold", p.cursor)
	}
	if p.writing() != nil && p.draftBox() == nil {
		t.Fatalf("there is no box for what is written on rows %d to %d", p.draft.From, p.draft.To)
	}
	if moved && p.width > 1 && p.sight() > 0 {
		if p.draftBox() != nil {
			if v.Cursor == nil {
				t.Fatalf("the cursor in the text is not in sight\n%s", strings.Join(lines, "\n"))
			}
		} else {
			i := p.at()
			if first := p.tops[i] + p.within; first < p.seen() || first >= p.top+p.height {
				t.Fatalf("the cursor is at row %d, and %d rows from %d are in sight\n%s", first, p.height, p.top, strings.Join(lines, "\n"))
			}
		}
	}
	if c := v.Cursor; c != nil && (c.X < 0 || c.X >= p.width || c.Y < 0 || c.Y >= p.height) {
		t.Fatalf("the cursor in the text is at %+v", *c)
	}
	if p.on != "" && p.box(p.on) == nil {
		t.Fatalf("the cursor is on comment %q, which is not there", p.on)
	}
	for i := range p.boxes {
		b := &p.boxes[i]
		if p.hidden(b.From) != nil || p.hidden(b.To) != nil {
			t.Fatalf("comment %q is on lines %d to %d, which are folded away", b.ID, b.From, b.To)
		}
		if it := p.items[b.item]; it.kind != boxItem || int(it.a) != i {
			t.Fatalf("item %d is not the box of comment %d", b.item, i)
		}
		if rows, _, _ := p.drawBox(b, 0, p.heightOf(b.item)); len(rows) != p.heightOf(b.item) {
			t.Fatalf("a box is drawn in %d rows, and counted as %d", len(rows), p.heightOf(b.item))
		}
	}
	if c, ok := p.Chosen(); ok && (p.hidden(c.From) != nil || p.hidden(c.To) != nil || c.From > c.To || c.Lines < 1) {
		t.Fatalf("%+v is chosen", c)
	}
	// The heights that were counted are those drawn.
	i := p.itemAt(p.top)
	for row, n := range map[int]int{int(p.items[i].a): p.code[0], int(p.items[i].b): p.code[1]} {
		if p.items[i].kind < foldItem && row >= 0 && len(p.shape(row, n).starts) > p.heightOf(i) {
			t.Fatalf("row %d is drawn in %d rows, and counted as %d", row, len(p.shape(row, n).starts), p.heightOf(i))
		}
	}
}

func TestRandom(t *testing.T) {
	for seed := range int64(60) {
		exercise(t, panetest.Seeded(seed), 60)
	}
}

func FuzzPane(f *testing.F) {
	f.Add([]byte("a seed of no meaning"))
	f.Add([]byte{0, 1, 2, 3, 250, 17, 99, 4, 4, 4, 31, 200, 7, 8, 9, 5, 0, 0, 1})
	f.Fuzz(func(t *testing.T, b []byte) {
		exercise(t, panetest.Fuzzed(b), min(len(b), 60))
	})
}

// big is a file of n lines of code, with a change in every hundredth.
func big(b testing.TB, n int) Content {
	with := map[int]string{}
	for i := 50; i < n; i += 100 {
		with[i] = "\tif err := run(ctx, \"日本\", i); err != nil { return fmt.Errorf(\"line %d: %w\", i, err) }\n"
	}
	line := "\tfor _, it := range items { sum += it.Price * it.Quantity } // adds up what is there"
	old := strings.Repeat(line+"\n", n)
	ls := strings.SplitAfter(old, "\n")
	for i, s := range with {
		ls[i] = s
	}
	return colored(b, "a.go", old, strings.Join(ls, ""))
}

func opened(b testing.TB, view string, c Content) *Pane {
	s := settings()
	s.View = view
	p := show(b, c, s, 170, 50)
	p.opened = []lines{{0, 1 << 40}}
	p.relayout(func() {})
	p.jump(p.total() / 2)
	return p
}

func BenchmarkView(b *testing.B) {
	for _, n := range []int{1_000, 100_000} {
		c := big(b, n)
		// So many lines get no colors, but a frame should not depend on that.
		of := big(b, 1_000).Colors
		c.Colors = func(r diff.Row) []highlight.Span {
			if r.New != 0 {
				r.New = (r.New-1)%1_000 + 1
			}
			if r.Old != 0 {
				r.Old = (r.Old-1)%1_000 + 1
			}
			return of(r)
		}
		plain := c
		plain.Colors = nil
		for name, c := range map[string]Content{"colors": c, "plain": plain} {
			for _, view := range []string{config.ViewUnified, config.ViewSplit} {
				b.Run(name+"-"+view+"-"+draw.Grouped(n).String(), func(b *testing.B) {
					p := opened(b, view, c)
					b.ReportAllocs()
					for b.Loop() {
						for _, l := range p.View().Lines {
							_ = l.String()
						}
					}
				})
			}
		}
	}
}

// BenchmarkMove is a key and the frame after it.
func BenchmarkMove(b *testing.B) {
	p := opened(b, config.ViewUnified, big(b, 100_000))
	d := 1
	for b.Loop() {
		p.Page(d)
		d = -d
		p.View()
	}
}

func BenchmarkResize(b *testing.B) {
	p := opened(b, config.ViewUnified, big(b, 100_000))
	w := 0
	for b.Loop() {
		w++
		p.SetSize(100+w%50, 50, false)
	}
}

func BenchmarkShow(b *testing.B) {
	c := big(b, 100_000)
	p := opened(b, config.ViewUnified, c)
	b.Run("same", func(b *testing.B) {
		for b.Loop() {
			p.Show(c, p.Place())
		}
	})
	b.Run("again", func(b *testing.B) {
		again := big(b, 100_001)
		at := p.Place()
		for b.Loop() {
			p.Show(again, at)
		}
	})
}

// BenchmarkLongLine is a frame in the middle of a line of two million bytes.
func BenchmarkLongLine(b *testing.B) {
	p := show(b, file(b, "a", "", strings.Repeat("var a=1;", 250_000)+"\n"), settings(), 170, 50)
	p.jump(p.total() / 2)
	for b.Loop() {
		p.View()
	}
}

// commented is c with n comments on it, one of three on several lines.
func commented(c Content, n int) Content {
	rows := len(c.Diff.Rows)
	for i := range n {
		from := i * rows / n
		c.Comments = append(c.Comments, Comment{ID: fmt.Sprint(i), From: from, To: min(from+i%3*2, rows-1),
			Where: text.Const("a.go:1"), Text: "This one can be simpler. 日本語も書く。\nWhat of the other?"})
	}
	return c
}

// BenchmarkComments is what a key costs in a file with many comments: a frame,
// a movement and a frame, and a character that is written and a frame.
func BenchmarkComments(b *testing.B) {
	for _, n := range []int{1_000, 100_000} {
		c := commented(big(b, n), 500)
		for _, view := range []string{config.ViewUnified, config.ViewSplit} {
			p := opened(b, view, c)
			name := view + "-" + draw.Grouped(n).String()
			b.Run("view-"+name, func(b *testing.B) {
				for b.Loop() {
					for _, l := range p.View().Lines {
						_ = l.String()
					}
				}
			})
			b.Run("move-"+name, func(b *testing.B) {
				d := 1
				for b.Loop() {
					p.Page(d)
					d = -d
					p.View()
				}
			})
			b.Run("write-"+name, func(b *testing.B) {
				p.Write(Comment{From: p.cursor, To: p.cursor, Where: text.Const("a.go:1")})
				for b.Loop() {
					p.Insert("x")
					p.Key("backspace")
					p.View()
				}
			})
			b.Run("write-lines-"+name, func(b *testing.B) {
				for b.Loop() {
					p.Insert("\n")
					p.Key("backspace")
					p.View()
				}
			})
			p.Done(c.Comments)
			b.Run("set-"+name, func(b *testing.B) {
				for b.Loop() {
					p.SetComments(c.Comments)
				}
			})
		}
	}
}
