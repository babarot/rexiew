package diffpane

import (
	"math"
	"unicode/utf8"

	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/pick"
)

// picking is the text that a drag over the code chooses, by the rows of the
// diff. A block of rendered Markdown is the first row it is made of, with its
// rows on the screen counted from 0.
type picking struct {
	pick.Choice
	// old tells that it is on the old side of two, which it stays on.
	old bool
}

// onSide is the row of the diff that an item has text of on the side of what is
// chosen, or -1.
func (p *Pane) onSide(i int) int {
	switch it := p.items[i]; it.kind {
	case lineItem:
		return int(it.a)
	case pairItem:
		if p.picked.old {
			return int(it.a)
		}
		return int(it.b)
	case blockItem:
		if len(p.rowsIn(&p.content.Rendered.Items[it.b])) > 0 {
			return int(it.a)
		}
	}
	return -1
}

// spot is the character at cell x of row n of item i. Where there is none it is
// the end of the text above, and at the top of the file the start of the first.
func (p *Pane) spot(i, n, x int) (pick.Point, bool) {
	for j := i; j >= 0; j-- {
		row := p.onSide(j)
		if row < 0 {
			continue
		}
		if j < i {
			n, x = p.heightOf(j)-1, math.MaxInt
		}
		it := p.items[j]
		if it.kind != blockItem {
			r, inside := p.codeRow(row, n)
			if !inside {
				x = math.MaxInt
			}
			return p.whole(r.At(p.pen, row, 0, x)), true
		}
		rows := p.rowsIn(&p.content.Rendered.Items[it.b])
		if n -= p.gapAbove(it); n < 0 {
			continue
		}
		if n >= len(rows) { // on what the pane says below the block
			n, x = len(rows)-1, math.MaxInt
		}
		return pick.Markdown(rows[n], blockLead).At(p.pen, row, n, x), true
	}
	for j := i; j < len(p.items); j++ {
		row := p.onSide(j)
		if row < 0 {
			continue
		}
		if it := p.items[j]; it.kind == blockItem {
			r := pick.Markdown(p.rowsIn(&p.content.Rendered.Items[it.b])[0], blockLead)
			return r.At(p.pen, row, 0, -1), true
		}
		r, _ := p.codeRow(row, 0)
		return p.whole(r.At(p.pen, row, 0, -1)), true
	}
	return pick.Point{}, false
}

// codeRow is row n on the screen of the line at row, and false when the line has
// fewer, as beside a longer one.
func (p *Pane) codeRow(row, n int) (r pick.Row, inside bool) {
	side := 0
	if p.split && !p.picked.old {
		side = 1
	}
	x, s := p.codeAt(side), p.shape(row, p.code[side])
	inside = n < len(s.starts)
	n = min(n, len(s.starts)-1)
	r = pick.Whole(s.text, x)
	r.To = s.code
	if p.settings.Wrap {
		r.From = min(s.starts[n], s.code)
		if n+1 < len(s.starts) {
			r.To = min(s.starts[n+1], s.code)
		}
	} else {
		r.X -= p.across
	}
	return r, inside
}

// pickFrom is for a press on the text of a line or a block, at cell x of row n of
// what it is drawn in.
func (p *Pane) pickFrom(row, n, x int) {
	p.picked = picking{old: p.split && x < p.sideAt(1)}
	if at, ok := p.spot(int(p.itemOf[row]), n, x); ok {
		p.picked.Start(at)
	}
}

// pickTo has what is chosen go on to a cell of the pane.
func (p *Pane) pickTo(x, y int) {
	at := min(max(p.top+min(max(y, p.around.Covered), p.height-1), 0), p.total()-1)
	i := p.itemAt(at)
	if to, ok := p.spot(i, at-p.tops[i], x); ok {
		p.picked.Move(to)
	}
}

// checkPick drops what is chosen when it is not on the screen as it was.
func (p *Pane) checkPick() {
	if !p.picked.Held() {
		return
	}
	p.picked.Check(func(row, n int) (string, bool) {
		if !p.hasLines() || row >= len(p.itemOf) || p.onSide(int(p.itemOf[row])) != row {
			return "", false
		}
		if p.blocks == nil {
			return p.shown(p.content.Diff.Rows[row].Text).String() + p.endingAfter(row), true
		}
		rows := p.rowsIn(&p.content.Rendered.Items[p.items[p.itemOf[row]].b])
		if n >= len(rows) {
			return "", false
		}
		return pick.Markdown(rows[n], blockLead).Text.String(), true
	})
}

// endingAfter is what stands in the shape of a line after its code.
func (p *Pane) endingAfter(row int) string {
	if e := p.ending(row).String(); e != "" {
		return " " + e
	}
	return ""
}

// pickedOf are the bytes chosen of the line at row, on the old side of two or
// not, by its text as it is shown.
func (p *Pane) pickedOf(row int, old bool) (from, to int, ok bool) {
	if p.split && p.picked.old != old {
		return 0, 0, false
	}
	return p.picked.In(row, 0)
}

// pickedText is what is chosen, as it is in the file and not as it is shown: a
// tab is a tab. What is folded away is not in it, as nobody has seen it.
func (p *Pane) pickedText() string {
	if !p.picked.Any() {
		return ""
	}
	var out pick.Text
	first, last := p.picked.Span()
	for i := int(p.itemOf[first]); i <= int(p.itemOf[last]); i++ {
		row := p.onSide(i)
		if row < 0 {
			continue
		}
		if it := p.items[i]; it.kind == blockItem {
			for n, r := range p.rowsIn(&p.content.Rendered.Items[it.b]) {
				if from, to, ok := p.picked.In(row, n); ok {
					out.Add(pick.Markdown(r, 0).Take(from, to), r.Glue)
				}
			}
			continue
		}
		if from, to, ok := p.picked.In(row, 0); ok {
			from, to = p.inFile(row, from, to)
			out.Add(p.content.Diff.Rows[row].Text[from:to], 0)
		}
	}
	return out.String()
}

// inFile are the bytes of the line at row that are shown at those from one up to
// another. A character that is shown as several, as a tab is, goes in whole.
func (p *Pane) inFile(row, from, to int) (start, end int) {
	src := p.content.Diff.Rows[row].Text
	if p.shown(src).String() == src { // as most lines are
		return min(from, len(src)), min(to, len(src))
	}
	at := 0
	start, end = len(src), len(src)
	for i := 0; i < len(src); {
		_, size := utf8.DecodeRuneInString(src[i:])
		if at >= to {
			return min(start, i), i
		}
		if at += len(p.shown(src[i : i+size]).String()); at > from {
			start = min(start, i)
		}
		i += size
	}
	return start, end
}

// whole is a point in a line of code with all of a character that is shown as
// several.
func (p *Pane) whole(at pick.Point) pick.Point {
	src := p.content.Diff.Rows[at.Line].Text
	from, to := p.inFile(at.Line, at.From, at.To)
	none := at.From == at.To
	at.From, at.To = len(p.shown(src[:from]).String()), len(p.shown(src[:to]).String())
	if none {
		at.To = at.From
	}
	return at
}

// Picked takes the text that is chosen, for when the mouse is released, and tells
// when it was lost because the text changed.
func (p *Pane) Picked() (chosen string, lost bool) {
	defer p.Unpick()
	return p.pickedText(), p.picked.Lost()
}

// Unpick drops the text that is chosen. The press it began with was no click.
func (p *Pane) Unpick() {
	if p.picked.Any() || p.picked.Lost() {
		p.mouse.clicked, p.mouse.line = false, false
	}
	p.picked = picking{}
}

// Sideways scrolls to the side by steps, as the wheel does, and reports whether
// lines can be longer than the pane at all.
func (p *Pane) Sideways(steps int) bool {
	if !p.hasLines() || p.blocks != nil || p.settings.Wrap {
		return false
	}
	p.across = min(max(p.across+steps*sideways, 0), p.maxAcross())
	return true
}

// Linked is where the link goes that is at a place of the pane, as it is written
// there, or empty.
func Linked(h draw.Hit) string {
	t, _ := h.Target.(rowTarget)
	return t.link
}
