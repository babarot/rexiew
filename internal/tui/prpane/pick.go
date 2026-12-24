package prpane

import (
	"math"

	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/pick"
)

// copied is what a drag takes of a row of the text: the row, and how many bytes
// are drawn before it. A row that is only drawn has none.
type copied struct {
	row  pick.Row
	at   int
	none bool
}

// rowTarget is a row of the text, or a link in it that starts at cell x.
type rowTarget struct {
	n, x int
	link string
}

// Linked is where the link goes that is at a place of the text, as it is written
// there, or empty.
func Linked(h draw.Hit) string {
	t, _ := h.Target.(rowTarget)
	return t.link
}

// spot is the character at cell x of row n of the text, and at the end of the one
// above where the row is only drawn.
func (b *body) spot(pen draw.Pen, n, x int) (pick.Point, bool) {
	for i := min(n, len(b.lines)-1); i >= 0; i-- {
		if l := &b.lines[i]; !l.none {
			return l.row.At(pen, i, 0, x), true
		}
		x = math.MaxInt
	}
	return pick.Point{}, false
}

// checkPick drops what is chosen when it is not where it was.
func (p *Pane) checkPick() {
	b := &p.body
	b.picked.Check(func(n, _ int) (string, bool) {
		if n >= len(b.lines) || b.lines[n].none {
			return "", false
		}
		return b.lines[n].row.Text.String(), true
	})
}

// Drag is for the mouse at a cell of the text with its button down, also outside
// of it: it chooses the characters from where it went down. Past the edge this
// scrolls by a row, and more is true for as long as it can.
func (p *Pane) Drag(x, y int) (more bool) {
	b := p.laid()
	if !b.picked.Held() || b.height <= 0 || len(b.lines) == 0 {
		return false
	}
	switch top := b.top; {
	case y < 0:
		b.scrollTo(top - 1)
		more = b.top > 0
	case y >= b.height:
		b.scrollTo(top + 1)
		more = b.top < len(b.lines)-b.height
	}
	if to, ok := b.spot(p.pen, b.top+min(max(y, 0), b.height-1), x); ok {
		b.picked.Move(to)
	}
	return more
}

// Picked takes the text that is chosen, for when the mouse is released, and tells
// when it was lost because the text changed. When the mouse did not move, it was a
// click: see pressRow.
func (p *Pane) Picked() (chosen string, lost bool) {
	b := &p.body
	if b.picked.Held() {
		p.laid()
		p.checkPick()
	}
	defer p.Unpick()
	if !b.picked.Any() {
		lost := b.picked.Lost()
		if n := b.again; !lost && n >= 0 && n < len(b.lines) && b.lines[n].item == p.chosen {
			p.openLong(n)
		}
		return "", lost
	}
	var out pick.Text
	first, last := b.picked.Span()
	for n := first; n <= last; n++ {
		l := &b.lines[n]
		if from, to, ok := b.picked.In(n, 0); ok && !l.none {
			out.Add(l.row.Take(from, to), l.row.Glue)
		}
	}
	return out.String(), false
}

// Unpick drops the text that is chosen.
func (p *Pane) Unpick() {
	p.body.picked.Drop()
	p.body.again = -1
}

// drawn is row n of the text as it is now, with the item that is chosen.
func (b *body) drawn(pen draw.Pen, n, chosen int) draw.Line {
	l := &b.lines[n]
	out, at := l.Line, l.at
	if l.item == chosen && l.lit.Width() > 0 {
		out, at = l.lit, l.litAt
	}
	from, to, ok := b.picked.In(n, 0)
	if !ok || l.none {
		return out
	}
	return l.row.Invert(pen, out, at, from, to)
}
