package diffpane

import (
	"image/color"
	"sort"
	"strings"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/field"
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
	if b.folded {
		return 1
	}
	rows := p.bodyHeight(b)
	if p.narrow {
		return 1 + rows + len(p.buttonRows(b))
	}
	return 1 + rows + 1
}

// bodyHeight is how many rows are between the top of a box and its bottom.
func (p *Pane) bodyHeight(b *box) int {
	if b.draft {
		return p.draft.field.Height()
	}
	n := len(b.rows)
	for _, r := range b.replies {
		n += 1 + len(r.rows)
	}
	return n
}

// label is a button of a box in words.
type label struct {
	what button
	text text.Line
	hot  bool // it waits to be pressed again
}

func (p *Pane) buttons(b *box) []label {
	if b.Sent != nil {
		return []label{{what: dismissButton, text: text.Const("dismiss")}}
	}
	if b.draft {
		cancel := label{what: cancelButton, text: text.Const("cancel")}
		if p.asking.what == cancelButton {
			cancel.text, cancel.hot = text.Const("click again to drop"), true
		}
		return []label{{what: saveButton, text: text.Const("save")}, cancel}
	}
	del := label{what: deleteButton, text: text.Const("delete")}
	if p.asking.what == deleteButton && p.asking.id == b.ID {
		del.text, del.hot = text.Const("click again to delete"), true
		if key := p.asking.key; key.String() != "" {
			del.text = text.Concat(key, text.Const(" again to delete"))
		}
	}
	return []label{{what: editButton, text: text.Const("edit")}, del}
}

const dot = " · " // between two buttons

// buttonRows are the buttons as they stand at the bottom of a narrow box: in
// one row, or in two when that is too wide.
func (p *Pane) buttonRows(b *box) [][]label {
	all := p.buttons(b)
	_, w := p.boxRoom()
	if len(all) > 1 && p.pen.Width(all[0].text)+len(dot)-1+p.pen.Width(all[1].text) > w-6 {
		return [][]label{all[:1], all[1:]}
	}
	return [][]label{all}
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

// drawBox draws the rows of a box from one up to another. cursor is where the
// cursor of the terminal is, when that is in one of them.
func (p *Pane) drawBox(b *box, from, to int) (rows []draw.Line, at draw.Places, cursor *draw.Point) {
	if b.folded {
		l, at := p.sentRow(b)
		return []draw.Line{l}, at, nil
	}
	x, w := p.boxRoom()
	on := !b.draft && p.on != "" && p.on == b.ID && !p.around.Idle
	lit := on || b.draft
	in := p.theme.Plain
	edge := draw.Style{Ink: p.theme.RangeSaved, Ground: in.Ground}
	switch {
	case b.Sent != nil:
		edge.Ink = p.sentEdge(on)
	case lit:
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
	last := 1 + p.bodyHeight(b)
	if b.draft {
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
	start := 1
	says := func(all []field.Row) {
		first := max(from-start, 0)
		for i, l := range p.bodyOf(b, all, first, to-start) {
			put(start+first+i, draw.Join(pad, line("│ "), p.pen.Fit(l, inside, in.Ground), line("│")))
		}
		start += len(all)
	}
	if b.draft {
		says(p.draft.field.Rows())
	} else {
		says(b.rows)
	}
	for _, r := range b.replies {
		put(start, draw.Join(pad, p.replyTop(r, w, lit, edge)))
		start++
		says(r.rows)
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
	switch {
	case b.Sent != nil:
		word = b.Sent.words()
		if lit {
			name.Ink = in.Text
		}
	case lit:
		name.Ink = edge.Ink
	}
	faint := style(in.Faint, false)

	head := []draw.Run{{Text: text.Const("╭─ "), Style: edge}, {Text: word, Style: name}}
	var after []draw.Run
	if b.Sent != nil && b.Sent.Change.String() != "" {
		change := p.changeStyle(b.Sent)
		change.Bold = true
		after = append(after, draw.Run{Text: text.Const(dot), Style: faint}, draw.Run{Text: b.Sent.Change, Style: change})
	}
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
		l, ps := p.drawButtons(b, lit, all)
		if full := draw.Join(draw.Blank(1, in.Ground), l, draw.Blank(1, in.Ground), end); full.Width()+20 <= w {
			end, places = full, ps.Move(1, 0)
		}
	}
	left := w - p.pen.Line(head...).Width() - p.pen.Line(after...).Width() - end.Width()
	if where := p.pen.CutStart(b.Where, left-len(dot)+1-1); where.String() != "" {
		head = append(head, draw.Run{Text: text.Concat(text.Const(dot), where), Style: faint})
	}
	start := p.pen.Line(append(head, after...)...)
	fill := max(w-start.Width()-end.Width(), 0)
	l := draw.Join(start, p.pen.Line(draw.Run{Text: text.Const("─").Repeat(fill), Style: edge}), end)
	return p.pen.Fit(l, w, in.Ground), places.Move(start.Width()+fill, 0)
}

// replyTop is the line between a reply and what is above it.
func (p *Pane) replyTop(r reply, w int, lit bool, edge draw.Style) draw.Line {
	in := p.theme.Plain
	name := draw.Style{Ink: in.Faint, Ground: in.Ground, Bold: true}
	if lit {
		name.Ink = in.Text
	}
	l := p.pen.Line(draw.Run{Text: text.Const("├─ "), Style: edge},
		draw.Run{Text: text.Concat(text.Const("reply "), r.at), Style: name}, draw.Run{Text: text.Const(" "), Style: edge})
	fill := text.Const("─").Repeat(max(w-l.Width()-1, 0))
	return p.pen.Fit(draw.Join(l, p.pen.Line(draw.Run{Text: text.Concat(fill, text.Const("┤")), Style: edge})), w, in.Ground)
}

// bodyOf is those of the rows of a text in a box from one up to another. Lines
// quoted from someone else, which start with >, are faint.
func (p *Pane) bodyOf(b *box, rows []field.Row, from, to int) []draw.Line {
	in := p.theme.Plain
	var quoted func(line int) bool
	if b.draft {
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
		if b.Sent != nil && p.on != b.ID {
			s.Ink = p.theme.Arrow
		}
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
	if c, ok := p.Chosen(); ok && c.How == ByMouse {
		lines := text.Const(" lines")
		if c.Lines == 1 {
			lines = text.Const(" line")
		}
		add(text.Concat(text.Const("+ comment on "), text.Int(c.Lines), lines), p.theme.Button, commentButton)
		add(text.Const("clear"), p.theme.ButtonFaint, clearButton)
		labels[len(labels)-1].Bold = false
		if p.choice.tapping && c.Lines == 1 {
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
// Comments that were sent have none.
func (p *Pane) zones(from, to int) []zone {
	var out []zone
	if a, b, ok := p.chosen(); ok {
		first, last := p.drawnOn(a, b)
		out = append(out, zone{a, b, p.itemOfLine(first), p.itemOfLine(last), true})
	}
	for i := range p.boxes {
		b := &p.boxes[i]
		if b.Sent != nil || b.first > to || b.last < from {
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
