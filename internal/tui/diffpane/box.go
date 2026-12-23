package diffpane

import (
	"image/color"
	"sort"
	"strings"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// boxIndent is how far a box stands from the left, and the buttons below a
// line, but not in the narrow form.
const boxIndent = 4

// boxRoom is where a box starts and how wide it is.
func (p *Pane) boxRoom() (x, width int) {
	if p.narrow {
		return 0, max(p.width-1, 0)
	}
	return boxIndent, max(p.width-1-boxIndent-1, 0)
}

// boxInside is the width of the text in a box, with a cell for the cursor after
// it. That cell is the blank before the frame, so a comment is broken in the
// same places when it is written and when it is saved.
func (p *Pane) boxInside() int {
	_, w := p.boxRoom()
	return max(w-3, 2)
}

func (p *Pane) boxHeight(b *box) int {
	rows := len(b.rows)
	if b.draft {
		rows = p.draft.field.Height()
	}
	if p.narrow {
		return 1 + rows + len(p.buttonRows(b))
	}
	return 1 + rows + 1
}

// label is a button of a box in words.
type label struct {
	what button
	text text.Line
	hot  bool // it waits to be pressed again
}

func (p *Pane) buttons(b *box) [2]label {
	if b.draft {
		cancel := label{what: cancelButton, text: text.Const("cancel")}
		if p.asking.what == cancelButton {
			cancel.text, cancel.hot = text.Const("click again to drop"), true
		}
		return [2]label{{what: saveButton, text: text.Const("save")}, cancel}
	}
	del := label{what: deleteButton, text: text.Const("delete")}
	if p.asking.what == deleteButton && p.asking.id == b.ID {
		del.text, del.hot = text.Const("click again to delete"), true
		if key := p.asking.key; key.String() != "" {
			del.text = text.Concat(key, text.Const(" again to delete"))
		}
	}
	return [2]label{{what: editButton, text: text.Const("edit")}, del}
}

const dot = " · " // between two buttons

// buttonRows are the buttons as they stand at the bottom of a narrow box: in
// one row, or in two when that is too wide.
func (p *Pane) buttonRows(b *box) [][]label {
	all := p.buttons(b)
	_, w := p.boxRoom()
	if p.pen.Width(all[0].text)+len(dot)-1+p.pen.Width(all[1].text) > w-6 {
		return [][]label{all[:1], all[1:]}
	}
	return [][]label{all[:]}
}

// drawButtons draws buttons one after another, and their places.
func (p *Pane) drawButtons(b *box, lit bool, labels []label) (draw.Line, draw.Places) {
	in := p.theme.Plain
	out := make([]draw.Label, 0, 3)
	for i, l := range labels {
		if i > 0 {
			out = append(out, draw.Label{Run: draw.Run{Text: text.Const(dot), Style: draw.Style{Ink: in.Faint, Ground: in.Ground}}})
		}
		s := draw.Style{Ink: in.Faint, Ground: in.Ground}
		switch {
		case l.hot:
			s.Ink, s.Bold = in.Comment, true
		case lit:
			s.Ink = in.Text
		}
		out = append(out, draw.Label{Run: draw.Run{Text: l.text, Style: s}, Target: buttonTarget{l.what, b.ID}})
	}
	return p.pen.Labels(out...)
}

// touch makes places in one row wider for a finger, over the blanks beside
// them: those before the first, between two and after the last.
func touch(at draw.Places, before, between, after int) {
	for i := range at {
		l, r := between/2, between-between/2
		if i == 0 {
			l = before
		}
		if i == len(at)-1 {
			r = after
		}
		at[i].X -= l
		at[i].W += l + r
	}
}

// drawBox draws the rows of a box from one up to another. cursor is where the
// cursor of the terminal is, when that is in one of them.
func (p *Pane) drawBox(b *box, from, to int) (rows []draw.Line, at draw.Places, cursor *draw.Point) {
	x, w := p.boxRoom()
	on := !b.draft && p.on != "" && p.on == b.ID
	lit := on || b.draft
	in := p.theme.Plain
	edge := draw.Style{Ink: p.theme.RangeSaved, Ground: in.Ground}
	if lit {
		edge.Ink = p.theme.Range
	}
	line := func(s string) draw.Line { return p.pen.Line(draw.Run{Text: text.Code(s), Style: edge}) }
	pad := draw.Blank(x, in.Ground)
	if on && x > 0 {
		pad = draw.Join(p.cursorMark(), draw.Blank(x-1, in.Ground))
	}

	at = draw.Places{{X: 0, W: p.width - 1, H: to - from, Target: boxTarget{b.ID, b.draft, from}}}
	add := func(row int, ps draw.Places) {
		if row >= from && row < to {
			at = append(at, ps.Move(0, row-from)...)
		}
	}
	rows = make([]draw.Line, 0, to-from)
	put := func(row int, l draw.Line) {
		if row >= from && row < to {
			rows = append(rows, l)
		}
	}

	inside := p.boxInside()
	body := p.bodyOf(b, max(from-1, 0), to-1)
	last := 1 + len(b.rows)
	if b.draft {
		last = 1 + p.draft.field.Height()
		first, end := max(from, 1), min(to, last)
		if first < end {
			at = append(at, draw.Place{X: x + 2, Y: first - from, W: inside, H: end - first, Target: textTarget{first - 1}})
		}
		if cx, cy := p.draft.field.Cursor(); cy+1 >= from && cy+1 < to {
			cursor = &draw.Point{X: x + 2 + cx, Y: cy + 1 - from}
		}
	}

	if from == 0 {
		top, ps := p.boxTop(b, w, lit, edge)
		put(0, draw.Join(pad, top))
		add(0, ps.Move(x, 0))
	}
	for i, l := range body {
		put(max(from-1, 0)+i+1, draw.Join(pad, line("│ "), p.pen.Fit(l, inside, in.Ground), line("│")))
	}
	if !p.narrow {
		put(last, draw.Join(pad, line("╰"+strings.Repeat("─", max(w-2, 0))+"╯")))
		return rows, at, cursor
	}
	buttons := p.buttonRows(b)
	for i, labels := range buttons {
		l, ps := p.drawButtons(b, lit, labels)
		start, end := line("│  "), line("│")
		fill := draw.Blank(max(w-4-l.Width(), 0), in.Ground)
		if i == len(buttons)-1 {
			start, end = line("╰─ "), line("╯")
			fill = draw.Join(draw.Blank(1, in.Ground), line(strings.Repeat("─", max(w-5-l.Width(), 0))))
		}
		touch(ps, 1, len(dot)-1, 1)
		put(last+i, draw.Join(start, l, fill, end))
		add(last+i, ps.Move(3, 0))
	}
	return rows, at, cursor
}

// boxTop is the top of a box: what it is and on which lines, and its buttons
// when there is room for them.
func (p *Pane) boxTop(b *box, w int, lit bool, edge draw.Style) (draw.Line, draw.Places) {
	in := p.theme.Plain
	style := func(c color.Color, bold bool) draw.Style { return draw.Style{Ink: c, Ground: in.Ground, Bold: bold} }
	word := text.Const("comment")
	if b.draft && b.ID != "" {
		word = text.Const("edit")
	}
	name := style(in.Faint, true)
	if lit {
		name.Ink = edge.Ink
	}
	faint := style(in.Faint, false)

	head := []draw.Run{{Text: text.Const("╭─ "), Style: edge}, {Text: word, Style: name}}
	var after []draw.Run
	if b.Stale {
		after = append(after, draw.Run{Text: text.Const(dot), Style: faint}, draw.Run{Text: text.Const("stale"), Style: style(in.Modified, true)})
	}
	if b.draft {
		if above, below := p.draft.field.More(); above+below > 0 {
			after = append(after, draw.Run{Text: text.Concat(text.Const(dot+"↑ "), text.Int(above), text.Const(" ↓ "), text.Int(below)), Style: faint})
		}
	}
	after = append(after, draw.Run{Text: text.Const(" "), Style: edge})

	end, places := p.pen.Line(draw.Run{Text: text.Const("─╮"), Style: edge}), draw.Places(nil)
	if !p.narrow {
		all := p.buttons(b)
		l, ps := p.drawButtons(b, lit, all[:])
		if full := draw.Join(draw.Blank(1, in.Ground), l, draw.Blank(1, in.Ground), end); full.Width()+20 <= w {
			end, places = full, ps.Move(1, 0)
		}
	}
	left := w - p.pen.Line(head...).Width() - p.pen.Line(after...).Width() - end.Width()
	if where := p.tail(b.Where, left-len(dot)+1-1); where.String() != "" {
		head = append(head, draw.Run{Text: text.Concat(text.Const(dot), where), Style: faint})
	}
	start := p.pen.Line(append(head, after...)...)
	fill := max(w-start.Width()-end.Width(), 0)
	l := draw.Join(start, p.pen.Line(draw.Run{Text: text.Const("─").Repeat(fill), Style: edge}), end)
	return p.pen.Fit(l, w, in.Ground), places.Move(start.Width()+fill, 0)
}

// tail is the end of l in w cells. The lines a comment is on stand at the end
// of where it is, and tell more than the start of the name.
func (p *Pane) tail(l text.Line, w int) text.Line {
	over := p.pen.Width(l) - w
	if over <= 0 {
		return l
	}
	if w < 2 {
		return text.Line{}
	}
	at := 0
	for over++; over > 0; { // and a cell for the dots
		n, cells := p.pen.Next(l, at)
		at, over = at+n, over-cells
	}
	return text.Concat(text.Const("…"), l.Slice(at, len(l.String())))
}

// bodyOf is the rows of the text of a comment from one up to another. Lines
// quoted from someone else, which start with >, are faint.
func (p *Pane) bodyOf(b *box, from, to int) []draw.Line {
	in := p.theme.Plain
	rows := b.rows
	var quoted func(line int) bool
	if b.draft {
		rows = p.draft.field.Rows()
		written := strings.Split(p.draft.field.Text(), "\n")
		quoted = func(line int) bool { return strings.HasPrefix(written[line], ">") }
	} else {
		quoted = func(line int) bool {
			first := sort.Search(len(rows), func(i int) bool { return rows[i].Line >= line })
			return strings.HasPrefix(rows[first].Text.String(), ">")
		}
	}
	to = min(to, len(rows))
	if from >= to {
		return nil
	}
	out := make([]draw.Line, 0, to-from)
	for _, r := range rows[from:to] {
		s := draw.Style{Ink: in.Text, Ground: in.Ground}
		if quoted(r.Line) {
			s.Ink = in.Faint
		}
		out = append(out, p.pen.Line(draw.Run{Text: r.Text, Style: s}))
	}
	return out
}

// offerRow is what can be done with the line that was pressed, or with the
// lines the mouse chose.
func (p *Pane) offerRow() (draw.Line, draw.Places) {
	ground := p.theme.Plain.Ground
	indent := boxIndent
	if p.narrow {
		indent = 2
	}
	gap := draw.Label{Run: draw.Run{Text: text.Const("  "), Style: draw.Style{Ground: ground}}}
	var labels []draw.Label
	add := func(name text.Line, f theme.Fill, what button) {
		if len(labels) > 0 {
			labels = append(labels, gap)
		}
		labels = append(labels, draw.Button(name, f, buttonTarget{what: what}))
	}
	after := 3 // blanks to press on, which there are at least
	if c, ok := p.Chosen(); ok && c.How == ByMouse {
		lines := text.Const(" lines")
		if c.Lines == 1 {
			lines = text.Const(" line")
		}
		add(text.Concat(text.Const("+ comment on "), text.Int(c.Lines), lines), p.theme.Button, commentButton)
		add(text.Const("clear"), p.theme.ButtonFaint, clearButton)
		labels[len(labels)-1].Bold = false
		if p.choice.tapping && c.Lines == 1 {
			after = 2
			labels = append(labels, draw.Label{Run: draw.Run{Text: text.Const("  tap the end"),
				Style: draw.Style{Ink: p.theme.Plain.Faint, Ground: ground}}})
		}
	} else {
		add(text.Const("+ comment"), p.theme.Button, commentButton)
		if p.narrow {
			add(text.Const("+ select"), p.theme.Button, selectButton)
		}
	}
	l, at := p.pen.Labels(labels...)
	if p.narrow {
		touch(at, indent, 2, after)
	}
	return draw.Join(draw.Blank(indent, ground), l), at.Move(indent, 0)
}

// zone is a range of lines that a comment is on, or will be.
type zone struct {
	from, to    int // rows of the diff
	first, last int // items
	strong      bool
}

// zones are the ranges that reach into the items from one to another. Those
// being chosen and written come first, as they are seen where ranges overlap.
func (p *Pane) zones(from, to int) []zone {
	var out []zone
	if a, b, ok := p.chosen(); ok {
		first, last := p.drawnOn(a, b)
		out = append(out, zone{a, b, p.itemOfLine(first), p.itemOfLine(last), true})
	}
	for i := range p.boxes {
		b := &p.boxes[i]
		if b.first > to || b.last < from {
			continue
		}
		m := zone{b.From, b.To, b.first, b.last, b.draft}
		if b.draft {
			out = append([]zone{m}, out...)
			continue
		}
		out = append(out, m)
	}
	return out
}
