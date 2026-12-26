package diffpane

import (
	"slices"
	"sort"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/mdrow"
	"github.com/babarot/rexiew/internal/tui/pick"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// View is the pane as it is now: as many lines as it is high, each as wide as
// it is, and what can be pressed, both from its top left corner.
type View struct {
	Lines  []draw.Line
	Places draw.Places
	// Cursor is where the cursor of the terminal is to be, and nil when no
	// text is being written in sight.
	Cursor *draw.Point
}

// View draws the pane. It changes nothing of what the pane shows.
func (p *Pane) View() View {
	v := View{Lines: make([]draw.Line, p.height)}
	if p.width == 0 || p.height == 0 {
		return v
	}
	ground := p.theme.Plain.Ground
	if !p.hasLines() {
		lines := p.noteRows()
		at := max((p.height-len(lines))/2-1, 0)
		for y := range v.Lines {
			var l draw.Line
			if y >= at && y-at < len(lines) {
				l = lines[y-at]
			}
			v.Lines[y] = p.pen.Fit(l, p.width, ground)
		}
		if y := at + len(lines) - 1; p.content.Note.hasButton() && y < p.height {
			w := p.pen.Line(p.noteButton()).Width()
			x := max((p.width-1-w)/2, 0)
			v.Places = draw.Places{{X: x, Y: y, W: min(w, p.width-x), H: 1, Target: NoteButton{}, Small: true}}
		}
		return v
	}

	room, bar := p.width-1, p.bar()
	in := p.Part(p.top, p.height)
	for y, l := range in.Lines {
		v.Lines[y] = draw.Join(l, bar.Cell(y, p.theme))
	}
	for y := len(in.Lines); y < p.height; y++ {
		v.Lines[y] = draw.Join(draw.Blank(room, ground), bar.Cell(y, p.theme))
	}
	v.Places, v.Cursor = in.Places, in.Cursor
	if bar.Shown() {
		v.Places = append(v.Places, draw.Place{X: room, W: 1, H: p.height, Target: barTarget{}})
	}
	return v
}

// Part draws up to n rows of the file, from one on, without the column of the
// scrollbar. There are fewer where the file ends. A file without lines has the
// rows of its note.
func (p *Pane) Part(from, n int) View {
	var v View
	room, ground := p.width-1, p.theme.Plain.Ground
	if room < 0 {
		return v
	}
	to := min(from+n, p.Rows())
	from = max(from, 0)
	if from >= to {
		return v
	}
	if !p.hasLines() {
		for _, l := range p.noteRows()[from:to] {
			v.Lines = append(v.Lines, p.pen.Fit(l, room, ground))
		}
		return v
	}
	first, last := p.itemAt(from), p.itemAt(to-1)
	zones := p.zones(first, last)
	for i := first; i <= last; i++ {
		y := len(v.Lines)
		rows, places, cursor := p.draw(i, max(from-p.tops[i], 0), min(p.heightOf(i), to-p.tops[i]), zones)
		if cursor != nil {
			v.Cursor = &draw.Point{X: max(min(cursor.X, room-1), 0), Y: y + cursor.Y}
		}
		for _, pl := range places.Move(0, y) {
			// What has no room is not seen, and so cannot be pressed.
			if pl.W = min(pl.W, room-pl.X); pl.W > 0 {
				v.Places = append(v.Places, pl)
			}
		}
		for _, l := range rows {
			v.Lines = append(v.Lines, p.pen.Fit(l, room, ground))
		}
	}
	return v
}

// noteRows are those of the note that is there in place of lines. View has them in
// the middle of the pane, a little above it.
func (p *Pane) noteRows() []draw.Line {
	n := p.content.Note
	if p.content.Diff != nil && n.Head.String() == "" {
		n = Empty()
	}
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
	switch {
	case n.Doing.String() != "":
		lines = append(lines, draw.Line{})
		say(n.Doing, draw.Style{Ink: in.Faint})
	case n.hasButton():
		l := p.pen.Line(p.noteButton())
		lines = append(lines, draw.Line{}, draw.Join(draw.Blank(max((room-l.Width())/2, 0), in.Ground), l))
	}
	return lines
}

func (n Note) hasButton() bool { return n.Button.String() != "" && n.Doing.String() == "" }

// noteButton is the button of the note as it is drawn.
func (p *Pane) noteButton() draw.Run {
	in, pad := p.theme.Selected, text.Const("  ")
	return draw.Run{Text: text.Concat(pad, p.content.Note.Button, pad), Style: draw.Style{Ink: in.Text, Ground: in.Ground, Bold: true}}
}

// draw draws the rows of the screen of item i from one up to another.
func (p *Pane) draw(i, from, to int, zones []zone) ([]draw.Line, draw.Places, *draw.Point) {
	it := p.items[i]
	switch it.kind {
	case boxItem:
		return p.drawBox(&p.boxes[it.a], from, to)
	case offerItem:
		l, places := p.offerRow()
		return []draw.Line{l}, places, nil
	case blockItem:
		rows, places := p.drawBlock(i, from, to, zones)
		return rows, places, nil
	}
	cursor := p.at() == i && !p.around.Idle
	room, height := p.width-1, p.heightOf(i)
	place := func(x, w, row int, numbers bool) draw.Place {
		return draw.Place{X: x, W: w, H: to - from, Target: rowTarget{row: row, first: from, numbers: numbers, x: x}}
	}
	lead := func(n int, on theme.Surface) draw.Line {
		return p.lead(cursor && n == 0, on, rangeLine(zones, i, n == 0, n == height-1))
	}
	if it.kind == foldItem {
		on, _ := p.theme.Line(theme.LineFold, cursor)
		if tinted(zones, int(it.a)) {
			on, _ = p.theme.Line(theme.LineRange, cursor)
		}
		return []draw.Line{p.foldRow(it, lead(0, on), on)}, draw.Places{place(0, room, int(it.a), false)}, nil
	}
	out := make([]draw.Line, 0, to-from)
	if it.kind == lineItem {
		s := p.newSide(int(it.a), 0, cursor, tinted(zones, int(it.a)))
		for n := from; n < to; n++ {
			out = append(out, draw.Join(lead(n, s.line), s.row(n)))
		}
		return out, draw.Places{place(0, room, int(it.a), false), place(0, p.codeAt(0)-1, int(it.a), true)}, nil
	}

	// Where the two sides are two rows, only the one the cursor is on has the
	// band, as a comment would be on that one.
	onOld, onNew := cursor, cursor
	if it.twoSided() {
		onOld, onNew = cursor && p.cursor == int(it.a), cursor && p.cursor == int(it.b)
	}
	old := p.newSide(int(it.a), 0, onOld, tinted(zones, int(it.a)))
	now := p.newSide(int(it.b), 1, onNew, tinted(zones, int(it.b)))
	if it.twoSided() && cursor {
		side := &old
		if onNew {
			side = &now
		}
		side.gutter = bold(p.pen, side.gutter)
	}
	left, _ := p.theme.Line(theme.LineSame, onOld)
	between, _ := p.theme.Line(theme.LineSame, onNew)
	rule := p.pen.Line(draw.Run{Text: text.Const("│"), Style: draw.Style{Ink: p.theme.Border, Ground: between.Ground}})
	for n := from; n < to; n++ {
		out = append(out, draw.Join(lead(n, left), old.row(n), rule, now.row(n)))
	}
	// An empty side is part of the line on the other.
	a, b := int(it.a), int(it.b)
	if a < 0 {
		a = b
	}
	if b < 0 {
		b = a
	}
	x := p.sideAt(1)
	return out, draw.Places{place(0, x, a, false), place(x, room-x, b, false),
		place(0, p.codeAt(0)-1, a, true), place(x, p.codeAt(1)-1-x, b, true)}, nil
}

// bold is l with all of its text bold.
func bold(pen draw.Pen, l draw.Line) draw.Line {
	runs := slices.Clone(l.Runs())
	for i := range runs {
		runs[i].Bold = true
	}
	return pen.Line(runs...)
}

// tinted reports whether a row is in any of the ranges.
func tinted(zones []zone, row int) bool {
	return slices.ContainsFunc(zones, func(m zone) bool { return m.from <= row && row <= m.to })
}

// ranged is the line beside a range of lines, in a row of the screen.
type ranged struct {
	line   text.Line // empty when there is none
	strong bool
}

// rangeLine is that line beside item i, in its first row, its last, or one
// between. A range of one line has none: the box below it tells enough.
func rangeLine(zones []zone, i int, first, last bool) ranged {
	for _, m := range zones {
		if m.from == m.to || i < m.first || i > m.last {
			continue
		}
		starts, ends := i == m.first && first, i == m.last && last
		switch {
		case starts && !ends:
			return ranged{text.Const("╭"), m.strong}
		case ends && !starts:
			return ranged{text.Const("╰"), m.strong}
		}
		return ranged{text.Const("│"), m.strong}
	}
	return ranged{}
}

// lead is the two cells every line starts with: the mark of the cursor, and
// the line beside a range of lines.
func (p *Pane) lead(mark bool, on theme.Surface, beside ranged) draw.Line {
	first, second := draw.Blank(1, p.theme.Plain.Ground), draw.Blank(1, on.Ground)
	if mark {
		first = p.cursorMark()
	}
	if beside.line.String() != "" {
		s := draw.Style{Ink: p.theme.RangeSaved, Ground: on.Ground}
		if beside.strong {
			s.Ink = p.theme.Range
		}
		second = p.pen.Line(draw.Run{Text: beside.line, Style: s})
	}
	return draw.Join(first, second)
}

func (p *Pane) cursorMark() draw.Line {
	return p.pen.Line(draw.Run{Text: text.Const("▎"),
		Style: draw.Style{Ink: p.theme.Plain.Text, Ground: p.theme.Plain.Ground, Bold: true}})
}

func (p *Pane) foldRow(it item, lead draw.Line, on theme.Surface) draw.Line {
	dots := right(text.Const("…"), p.digits)
	if !p.narrow {
		dots = text.Concat(dots, text.Const(" "), dots)
	}
	f := p.foldAt(int(it.a))
	l := draw.Join(lead, p.pen.Line(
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
	// from and to are the bytes of the text that a drag has chosen.
	from, to int
}

// newSide makes the line at row ready to draw, or the empty side of a pair
// when row is below 0. n is 0 for the old side, and 1 for the new. A range of
// lines has a color of its own in place of that of the change.
func (p *Pane) newSide(row, n int, cursor, inRange bool) side {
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
	if inRange {
		kind = theme.LineRange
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
	if p.content.Whole {
		mark = text.Line{}
	}
	s.line = line
	s.gutter = p.pen.Line(
		draw.Run{Text: text.Concat(p.numbers(r, n), mark, text.Const(" ")), Style: draw.Style{Ink: ink, Ground: line.Ground}})
	sh := p.shape(row, s.cells)
	s.shaped = *sh
	s.paint = paint{pen: p.pen, text: sh.text, code: sh.code, line: line, word: word, spans: p.spansOf(row, sh),
		marks: p.marks(row, sh), fill: p.foundFill(cursor), strong: cursor}
	if from, to, ok := p.pickedOf(row, n == 0); ok {
		s.from, s.to = from, min(to, sh.code)
	}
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
	if p.split || p.narrow || p.content.Whole {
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
		code = s.part(s.starts[n], end)
	} else {
		from := s.p.across
		part := pen.Part(s.text, from, from+s.cells)
		more := part.End < len(s.text.String())
		if more {
			part = pen.Part(s.text, from, from+s.cells-1)
		}
		code = draw.Join(draw.Blank(part.Lead, ground), s.part(part.Start, part.End))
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

// part is the bytes from start up to end of the line as they are drawn.
func (s *side) part(start, end int) draw.Line {
	return pick.Invert(s.p.pen, s.paint.part(start, end), s.from-start, s.to-start)
}

// paint is the colors of a line of code.
type paint struct {
	pen        draw.Pen
	text       text.Line
	code       int // where the code ends in text
	line, word theme.Surface
	*spans
	// marks are the words that are looked for, in fill, and bold when strong.
	marks  []diff.Span
	fill   theme.Fill
	strong bool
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
	shown := highlight.Offsets(src, func(part string) int { return len(p.shown(part).String()) })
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
	marks := c.marks[sort.Search(len(c.marks), func(i int) bool { return c.marks[i].End > start }):]
	at := start
	for at < min(end, c.code) {
		for len(marks) > 0 && marks[0].End <= at {
			marks = marks[1:]
		}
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
		marked := len(marks) > 0 && marks[0].Start <= at
		switch {
		case marked:
			next = min(next, marks[0].End)
		case len(marks) > 0:
			next = min(next, marks[0].Start)
		}
		next = min(c.pen.Boundary(c.text, at, next), end)
		style := mdrow.CodeStyle(on.Inks, kind)
		style.Ground = on.Ground
		if marked {
			style = draw.Style{Ink: c.fill.Text, Ground: c.fill.Ground, Bold: c.strong}
		}
		runs = append(runs, draw.Run{Text: c.text.Slice(at, next), Style: style})
		at = next
	}
	if at < end {
		runs = append(runs, draw.Run{Text: c.text.Slice(at, end), Style: draw.Style{Ink: c.line.Faint, Ground: c.line.Ground}})
	}
	return c.pen.Line(runs...)
}
