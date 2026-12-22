package diffpane

import (
	"sort"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// View is the pane as it is now: as many lines as it is high, each as wide as
// it is, and what can be pressed, both from its top left corner.
type View struct {
	Lines  []draw.Line
	Places draw.Places
}

// View draws the pane. It changes nothing of what the pane shows.
func (p *Pane) View() View {
	v := View{Lines: make([]draw.Line, p.height)}
	if p.width == 0 || p.height == 0 {
		return v
	}
	ground := p.theme.Plain.Ground
	if !p.hasLines() {
		note := p.content.Note
		if p.content.Diff != nil && note.Head.String() == "" {
			note = Empty()
		}
		for y, l := range p.note(note) {
			v.Lines[y] = p.pen.Fit(l, p.width, ground)
		}
		return v
	}

	room, bar := p.width-1, p.bar()
	put := func(y int, l draw.Line) {
		v.Lines[y] = draw.Join(p.pen.Fit(l, room, ground), bar.Cell(y, p.theme))
	}
	y, i := 0, p.itemAt(p.top)
	for skip := p.top - p.tops[i]; y < p.height && i < len(p.items); i, skip = i+1, 0 {
		rows, places := p.draw(i, skip, min(p.heightOf(i), skip+p.height-y))
		v.Places = append(v.Places, places.Move(0, y)...)
		for _, l := range rows {
			put(y, l)
			y++
		}
	}
	for ; y < p.height; y++ {
		put(y, draw.Line{})
	}
	if bar.Shown() {
		v.Places = append(v.Places, draw.Place{X: room, W: 1, H: p.height, Target: barTarget{}})
	}
	return v
}

// note is a note in the middle of the pane, a little above it.
func (p *Pane) note(n Note) []draw.Line {
	in := p.theme.Plain
	room := p.width - 1
	var lines []draw.Line
	say := func(t text.Line, s draw.Style) {
		if t.String() == "" {
			return
		}
		s.Ground = in.Ground
		for _, row := range p.pen.WrapWords(t, max(room-4, 1)) {
			l := p.pen.Line(draw.Run{Text: row, Style: s})
			lines = append(lines, draw.Join(draw.Blank((room-l.Width())/2, in.Ground), l))
		}
	}
	head := draw.Style{Ink: in.Text, Bold: true}
	switch n.Tone {
	case Bad:
		head.Ink = in.Deleted
	case Quiet:
		head = draw.Style{Ink: in.Faint}
	}
	say(n.Head, head)
	if len(n.Why) > 0 {
		lines = append(lines, draw.Line{})
	}
	for _, t := range n.Why {
		say(t, draw.Style{Ink: in.Faint})
	}
	out := make([]draw.Line, p.height)
	copy(out[max((p.height-len(lines))/2-1, 0):], lines)
	return out
}

// draw draws the rows of the screen of item i from one up to another.
func (p *Pane) draw(i, from, to int) ([]draw.Line, draw.Places) {
	it := p.items[i]
	cursor := int(p.itemOf[p.cursor]) == i
	room := p.width - 1
	place := func(x, w, row int) draw.Place {
		return draw.Place{X: x, W: w, H: to - from, Target: rowTarget{row, from}}
	}
	if it.kind == foldItem {
		return []draw.Line{p.foldRow(it, cursor)}, draw.Places{place(0, room, int(it.a))}
	}
	out := make([]draw.Line, 0, to-from)
	if it.kind == lineItem {
		s := p.newSide(int(it.a), 0, cursor)
		for n := from; n < to; n++ {
			out = append(out, draw.Join(p.lead(cursor && n == 0, s.line), s.row(n)))
		}
		return out, draw.Places{place(0, room, int(it.a))}
	}

	old, now := p.newSide(int(it.a), 0, cursor), p.newSide(int(it.b), 1, cursor)
	between, _ := p.theme.Line(theme.LineSame, cursor)
	rule := p.pen.Line(draw.Run{Text: text.Const("│"), Style: draw.Style{Ink: p.theme.Border, Ground: between.Ground}})
	for n := from; n < to; n++ {
		out = append(out, draw.Join(p.lead(cursor && n == 0, between), old.row(n), rule, now.row(n)))
	}
	// An empty side is part of the line on the other.
	a, b := int(it.a), int(it.b)
	if a < 0 {
		a = b
	}
	if b < 0 {
		b = a
	}
	x := 2 + old.width + 1
	return out, draw.Places{place(0, x, a), place(x, room-x, b)}
}

// lead is the two cells every line starts with: the mark of the cursor, and
// the line beside a range of lines that a comment is on, which there is none
// of yet.
func (p *Pane) lead(mark bool, on theme.Surface) draw.Line {
	first := draw.Blank(1, p.theme.Plain.Ground)
	if mark {
		first = p.cursorMark()
	}
	return draw.Join(first, draw.Blank(1, on.Ground))
}

func (p *Pane) cursorMark() draw.Line {
	return p.pen.Line(draw.Run{Text: text.Const("▎"),
		Style: draw.Style{Ink: p.theme.Plain.Text, Ground: p.theme.Plain.Ground, Bold: true}})
}

func (p *Pane) foldRow(it item, cursor bool) draw.Line {
	on, _ := p.theme.Line(theme.LineFold, cursor)
	dots := right(text.Const("…"), p.digits)
	if !p.narrow {
		dots = text.Concat(dots, text.Const(" "), dots)
	}
	f := p.foldAt(int(it.a))
	l := draw.Join(p.lead(cursor, on), p.pen.Line(
		draw.Run{Text: text.Concat(dots, text.Const("  ")), Style: draw.Style{Ink: on.Faint, Ground: on.Ground}},
		draw.Run{Text: foldLabel(*f, p.narrow), Style: draw.Style{Ink: on.Fold, Ground: on.Ground}},
	))
	return p.pen.Fit(l, p.width-1, on.Ground)
}

// right is t at the right of w cells. It is for what this package writes, of
// one cell a character.
func right(t text.Line, w int) text.Line {
	n := 0
	for range t.String() {
		n++
	}
	return text.Concat(text.Const(" ").Repeat(w-n), t)
}

// side is a line of the diff in the column it is drawn in.
type side struct {
	p     *Pane
	width int // of the gutter and the code
	cells int // of the code
	line  theme.Surface
	// gutter is the numbers and the sign. A row after the first has blanks.
	gutter draw.Line
	shaped
	paint paint
}

// newSide makes the line at row ready to draw, or the empty side of a pair
// when row is below 0. n is 0 for the old side, and 1 for the new.
func (p *Pane) newSide(row, n int, cursor bool) side {
	s := side{p: p, cells: p.code[n], width: p.gutter() + p.code[n]}
	if !p.split {
		s.width = p.width - 1 - 2 // what the lead leaves
	}
	if row < 0 {
		s.line, _ = p.theme.Line(theme.LineMissing, cursor)
		return s
	}
	r := p.content.Diff.Rows[row]
	kind, sign, mark := theme.LineSame, text.Const(" "), text.Const(" ")
	switch r.Kind {
	case diff.Added:
		kind, sign = theme.LineAdded, text.Const("+")
	case diff.Deleted:
		kind, sign = theme.LineDeleted, text.Const("-")
	}
	line, word := p.theme.Line(kind, cursor)
	ink := line.Faint
	switch r.Kind {
	case diff.Added:
		ink, mark = line.Added, text.Const("▎")
	case diff.Deleted:
		ink, mark = line.Deleted, text.Const("▎")
	}
	if p.settings.Signs {
		mark = sign
	}
	s.line = line
	s.gutter = p.pen.Line(
		draw.Run{Text: text.Concat(p.numbers(r, n), mark, text.Const(" ")), Style: draw.Style{Ink: ink, Ground: line.Ground}})
	sh := p.shape(row, s.cells)
	s.shaped = *sh
	s.paint = paint{pen: p.pen, text: sh.text, code: sh.code, line: line, word: word, spans: p.spansOf(row, sh)}
	return s
}

// numbers are the line numbers of a row with the blanks after each.
func (p *Pane) numbers(r diff.Row, side int) text.Line {
	number := func(n int) text.Line {
		if n == 0 {
			return text.Const(" ").Repeat(p.digits + 1)
		}
		return text.Concat(right(text.Int(n), p.digits), text.Const(" "))
	}
	one := r.New
	if one == 0 || p.split && side == 0 {
		one = r.Old
	}
	if p.split || p.narrow {
		return number(one)
	}
	return text.Concat(number(r.Old), number(r.New))
}

// row is row n of the line on the screen.
func (s *side) row(n int) draw.Line {
	pen, ground := s.p.pen, s.line.Ground
	if n >= len(s.starts) { // the other side is taller
		return draw.Blank(s.width, ground)
	}
	gutter := s.gutter
	if n > 0 {
		gutter = draw.Blank(gutter.Width(), ground)
	}
	var code draw.Line
	if s.p.settings.Wrap {
		end := len(s.text.String())
		if n+1 < len(s.starts) {
			end = s.starts[n+1]
		}
		code = s.paint.part(s.starts[n], end)
	} else {
		from := s.p.across
		part := pen.Part(s.text, from, from+s.cells)
		more := part.End < len(s.text.String())
		if more {
			part = pen.Part(s.text, from, from+s.cells-1)
		}
		code = draw.Join(draw.Blank(part.Lead, ground), s.paint.part(part.Start, part.End))
		if more {
			style := draw.Style{Ink: s.line.Text, Ground: ground}
			if runs := code.Runs(); len(runs) > 0 {
				style.Ink, style.Ground = runs[len(runs)-1].Ink, runs[len(runs)-1].Ground
			}
			code = draw.Join(code, pen.Line(draw.Run{Text: text.Const("…"), Style: style}))
		}
	}
	return pen.Fit(draw.Join(gutter, code), s.width, ground)
}

// paint is the colors of a line of code.
type paint struct {
	pen        draw.Pen
	text       text.Line
	code       int // where the code ends in text
	line, word theme.Surface
	*spans
}

// spans are the parts of a line, by the bytes of the text as it is shown.
type spans struct {
	syntax []highlight.Span
	words  []diff.Span
}

// spansOf are the spans of the line at row, whose shape is s. They are kept
// with it, and so for the next frame where it is.
func (p *Pane) spansOf(row int, s *shaped) *spans {
	if s.spans == nil {
		s.spans = p.newSpans(row, s.text.String()[:s.code])
	}
	return s.spans
}

func (p *Pane) newSpans(row int, code string) *spans {
	out := &spans{}
	r := p.content.Diff.Rows[row]
	if p.content.Colors != nil {
		out.syntax = p.content.Colors(r)
	}
	if p.content.Words != nil {
		out.words = p.content.Words(row)
	}
	src := r.Text
	if code == src {
		return out
	}
	// The spans are places in the file, and tabs and what cannot be seen
	// are shown longer than they are there.
	at, shownAt := 0, 0
	shown := func(to int) int {
		to = min(max(to, 0), len(src))
		for to > 0 && to < len(src) && src[to]&0xc0 == 0x80 { // not inside a character
			to--
		}
		if to < at { // the two lists are gone through one after the other
			at, shownAt = 0, 0
		}
		shownAt += len(p.shown(src[at:to]).String())
		at = to
		return shownAt
	}
	syntax := make([]highlight.Span, len(out.syntax))
	for i, s := range out.syntax {
		start := shown(s.Start)
		syntax[i] = highlight.Span{Start: start, End: shown(s.End), Kind: s.Kind}
	}
	words := make([]diff.Span, len(out.words))
	for i, s := range out.words {
		start := shown(s.Start)
		words[i] = diff.Span{Start: start, End: shown(s.End)}
	}
	return &spans{syntax, words}
}

// part is the bytes from start up to end of the line in their colors.
func (c *paint) part(start, end int) draw.Line {
	var runs []draw.Run
	// A long line has many spans before the row to draw.
	syntax := c.syntax[sort.Search(len(c.syntax), func(i int) bool { return c.syntax[i].End > start }):]
	words := c.words[sort.Search(len(c.words), func(i int) bool { return c.words[i].End > start }):]
	at := start
	for at < min(end, c.code) {
		for len(syntax) > 0 && syntax[0].End <= at {
			syntax = syntax[1:]
		}
		for len(words) > 0 && words[0].End <= at {
			words = words[1:]
		}
		next, on, kind := min(end, c.code), c.line, highlight.Kind(0)
		if len(words) > 0 {
			if words[0].Start <= at {
				on, next = c.word, min(next, words[0].End)
			} else {
				next = min(next, words[0].Start)
			}
		}
		if len(syntax) > 0 {
			if syntax[0].Start <= at {
				kind, next = syntax[0].Kind, min(next, syntax[0].End)
			} else {
				next = min(next, syntax[0].Start)
			}
		}
		next = min(c.pen.Boundary(c.text, at, next), end)
		style := ink(on.Inks, kind)
		style.Ground = on.Ground
		runs = append(runs, draw.Run{Text: c.text.Slice(at, next), Style: style})
		at = next
	}
	if at < end {
		runs = append(runs, draw.Run{Text: c.text.Slice(at, end), Style: draw.Style{Ink: c.line.Faint, Ground: c.line.Ground}})
	}
	return c.pen.Line(runs...)
}
