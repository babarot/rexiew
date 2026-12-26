package diffpane

import (
	"slices"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/markdown"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/mdrow"
	"github.com/babarot/rexiew/internal/tui/pick"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// Rendered is a Markdown file as blocks. The pane shows it in place of the
// lines of the diff, with one item for each block and for each place where
// lines were removed. The cursor, the comments and the lines chosen stay rows
// of the diff all the same: a block is all the rows it is made of. So nothing
// has to be told apart outside of the pane, and nothing is lost on the way from
// one view to the other.
type Rendered struct {
	Doc *markdown.Doc
	// Items are those of Doc, by the rows of Content.Diff.
	Items []markdown.Item
	// Code are the parts of a piece of code, and nil when they are not known.
	// When they come later than the text, give them to SetCode.
	Code func(markdown.Code) highlight.Lines
	// Source is the key that shows the source, for telling of changes that are
	// not seen here, and empty when there is none.
	Source text.Line
}

const (
	// blockLead is what stands before the text of a block: the mark of the
	// cursor, the line of a range, the bar of a change and a blank.
	blockLead = 4
	// minBlock is the narrowest a block is laid out, as minCode is for a line.
	minBlock = 8
)

// Rendered reports whether the pane shows blocks, and not lines.
func (p *Pane) Rendered() bool { return p.blocks != nil }

// SetRendered shows the file as blocks, or as lines when r is nil. The cursor
// stays on the line of the source it is on, at the same height, and where that
// was folded away the lines are opened. Lines being chosen are not any more:
// they would be others.
func (p *Pane) SetRendered(r *Rendered) {
	if !p.hasLines() || (r == nil) == (p.blocks == nil) {
		p.relayout(func() { p.content.Rendered = r })
		return
	}
	p.settle()
	p.choice = choice{}
	seen := p.height > 0
	if p.on != "" || p.writing() != nil { // a box is as high in both
		p.relayout(func() { p.content.Rendered = r })
		p.unfold(p.cursor)
	} else {
		row, y := p.cursor, p.heightAt(p.cursor)-p.top
		in := y >= p.around.Covered && y < p.height
		if !in {
			row, y = p.rowAt(p.seen()), p.around.Covered
		}
		p.content.Rendered = r
		p.build()
		p.unfold(p.cursor)
		p.unfold(row)
		p.within = 0
		if p.heightOf(p.at()) > p.sight() {
			p.within = p.heightAt(p.cursor) - p.tops[p.at()]
		}
		p.scrollTo(p.heightAt(row) - y)
		if in {
			p.follow(0)
		}
	}
	if !seen {
		p.follow(p.settings.ScrollOff)
	}
}

// SetAsSource changes Content.AsSource. Nothing moves.
func (p *Pane) SetAsSource(why text.Line) { p.content.AsSource = why }

// SetSourceKey changes Rendered.Source, which the blocks tell.
func (p *Pane) SetSourceKey(key text.Line) {
	if r := p.content.Rendered; r != nil && r.Source != key {
		with := *r
		with.Source = key
		p.relayout(func() { p.content.Rendered = &with })
	}
}

// SetCode gives the parts of the code in the blocks, as SetColors does for the
// lines.
func (p *Pane) SetCode(code func(markdown.Code) highlight.Lines) {
	if r := p.content.Rendered; r != nil {
		with := *r
		with.Code = code
		p.content.Rendered = &with
	}
}

// unfold opens the fold that a row is in.
func (p *Pane) unfold(row int) {
	if f := p.hidden(row); f != nil {
		p.open(row)
	}
}

// heightAt is the row of the screen that a row of the diff is at. In a block it
// is about there.
func (p *Pane) heightAt(row int) int {
	i := int(p.itemOf[row])
	it := p.items[i]
	if it.kind != blockItem {
		return p.tops[i]
	}
	gap := p.gapAbove(it)
	at := &p.content.Rendered.Items[it.b]
	if at.Block < 0 {
		return p.tops[i] + gap
	}
	b := &p.content.Rendered.Doc.Blocks[at.Block]
	return p.tops[i] + gap + mdrow.RowAt(b, p.lineAt(row), p.heightOf(i)-gap)
}

// rowAt is the row of the diff that a row of the screen is of, the way back
// from heightAt.
func (p *Pane) rowAt(y int) int {
	i := p.itemAt(y)
	it := p.items[i]
	switch it.kind {
	case boxItem:
		return p.boxes[it.a].To
	case offerItem:
		i--
		it = p.items[i]
	}
	if it.kind != blockItem {
		return p.rowOf(int32(i))
	}
	at := &p.content.Rendered.Items[it.b]
	if at.Block < 0 {
		return at.From
	}
	gap := p.gapAbove(it)
	line := mdrow.LineAt(&p.content.Rendered.Doc.Blocks[at.Block], y-p.tops[i]-gap, p.heightOf(i)-gap)
	rows := p.content.Diff.Rows
	for r := at.From; r <= at.To; r++ {
		if rows[r].New == line {
			return r
		}
	}
	return at.From
}

// lineAt is the line of the new version that a row is, or the one before it.
func (p *Pane) lineAt(row int) int {
	rows := p.content.Diff.Rows
	for ; row >= 0; row-- {
		if rows[row].New != 0 {
			return rows[row].New
		}
	}
	return 0
}

// moveIn has the row of the diff go along where the cursor goes on inside of a
// block taller than the pane.
func (p *Pane) moveIn() {
	if i := p.at(); p.items[i].kind == blockItem && p.heightOf(i) > p.sight() {
		p.cursor = p.rowAt(p.tops[i] + p.within)
	}
}

// placeBlocks is placeLines for the blocks. Every row is in an item, those that
// are not drawn too, since a comment can be on any: changed ones right above a
// block that changed are in that block, as they are one change with it, and else
// a row is in the item before it.
func (p *Pane) placeBlocks() {
	rows, items := p.content.Diff.Rows, p.content.Rendered.Items
	p.lineOf = make([]int32, len(rows))
	p.lines = make([]item, len(items))
	at := 0
	for i, it := range items {
		first := it.From
		for first > at && rows[first].Kind != diff.Same && rows[first-1].Kind != diff.Same {
			first--
		}
		for ; at < first; at++ {
			p.lineOf[at] = int32(max(i-1, 0))
		}
		for ; at <= it.To; at++ {
			p.lineOf[at] = int32(i)
		}
		p.lines[i] = item{blockItem, int32(it.From), int32(i)}
	}
	for ; at < len(rows); at++ {
		p.lineOf[at] = int32(len(items) - 1)
	}
}

// reach is all rows of the block that a row is in, and that row alone among
// lines.
func (p *Pane) reach(row int) (from, to int) {
	if p.blocks == nil {
		return row, row
	}
	it := &p.content.Rendered.Items[p.lineOf[row]]
	return it.From, it.To
}

// stopIn is the row for a cursor that comes to a block: the first, but where
// something changed that is not seen that change, as one goes to the source to
// see it.
func (p *Pane) stopIn(it item) int {
	at := &p.content.Rendered.Items[it.b]
	if at.Hidden || at.Unseen {
		rows := p.content.Diff.Rows
		for r := at.From; r <= at.To; r++ {
			if rows[r].Kind != diff.Same {
				return r
			}
		}
	}
	return at.From
}

// startsRun reports whether item i is the first of a run of changes. Several
// blocks added at once are one, as their lines are in the source.
func (p *Pane) startsRun(i int) bool {
	items := p.content.Rendered.Items
	if items[i].Change == markdown.Same {
		return false
	}
	if i == 0 || items[i-1].Change == markdown.Same {
		return true
	}
	return slices.ContainsFunc(p.content.Diff.Rows[items[i-1].To:items[i].From+1], func(r diff.Row) bool { return r.Kind == diff.Same })
}

// changeFrom is the first row of the next run of changes from a block on, in
// steps of by, or -1.
func (p *Pane) changeFrom(i, by int) int {
	for ; i >= 0 && i < len(p.lines); i += by {
		if p.startsRun(i) {
			return p.stopIn(p.lines[i])
		}
	}
	return -1
}

// gapAbove is how many empty rows stand above a block. They are its own, so
// that the box of a comment is right below the block it is on.
func (p *Pane) gapAbove(it item) int {
	r := p.content.Rendered
	if it.b == 0 {
		return 0
	}
	gap := func(i int) int {
		if i < len(r.Items) && r.Items[i].Block >= 0 && !r.Doc.Blocks[r.Items[i].Block].Gap {
			return 0
		}
		return 1
	}
	if r.Items[it.b].Block < 0 { // an item of a list that is gone stands as the others do
		return gap(int(it.b) + 1)
	}
	return gap(int(it.b))
}

// said is what the pane itself says of a block, in rows: that lines were
// removed there, or that a change in it is not seen.
func (p *Pane) said(it *markdown.Item) []text.Line {
	var say text.Line
	switch lines := text.Const(" lines"); {
	case it.Block < 0:
		if it.Count == 1 {
			lines = text.Const(" line")
		}
		say = text.Concat(text.Const("− "), draw.Grouped(it.Count), lines, text.Const(" removed"))
	case it.Lost > 0:
		lines = text.Const(" lines no longer render")
		if it.Lost == 1 {
			lines = text.Const(" line no longer renders")
		}
		say = p.toSource(text.Concat(draw.Grouped(it.Lost), lines))
	case it.Hidden:
		lines = text.Const(" changed lines don't render")
		if it.Count == 1 {
			lines = text.Const(" changed line doesn't render")
		}
		say = p.toSource(text.Concat(draw.Grouped(it.Count), lines))
	case it.Unseen:
		say = p.toSource(text.Const("a change here doesn't render"))
	default:
		return nil
	}
	return p.pen.WrapWords(say, p.code[0])
}

func (p *Pane) toSource(what text.Line) text.Line {
	what = text.Concat(text.Const("⚠ "), what)
	if key := p.content.Rendered.Source; key.String() != "" {
		what = text.Concat(what, text.Const(" · "), key, text.Const(" to see"))
	}
	return what
}

// rowsIn are the rows of what a block says, and none where it is not drawn.
func (p *Pane) rowsIn(it *markdown.Item) []markdown.Row {
	if it.Block < 0 || it.Hidden {
		return nil
	}
	return p.blocks.Of(it.Block)
}

func (p *Pane) measureBlock(it item) int {
	at := &p.content.Rendered.Items[it.b]
	return p.gapAbove(it) + len(p.rowsIn(at)) + len(p.said(at))
}

// drawBlock draws the rows of a block from one up to another.
func (p *Pane) drawBlock(i, from, to int, zones []zone) ([]draw.Line, draw.Places) {
	it := p.items[i]
	r := p.content.Rendered
	at := &r.Items[it.b]
	cursor := p.at() == i && !p.around.Idle
	kind := theme.LineSame
	if slices.ContainsFunc(zones, func(z zone) bool { return z.first <= i && i <= z.last }) {
		kind = theme.LineRange
	}
	on, _ := p.theme.Line(kind, cursor)
	run := func(t text.Line, s draw.Style) draw.Line {
		s.Ground = on.Ground
		return p.pen.Line(draw.Run{Text: t, Style: s})
	}
	bar := draw.Blank(1, on.Ground)
	switch at.Change {
	case markdown.Added:
		bar = run(text.Const("▎"), draw.Style{Ink: on.Added})
	case markdown.Changed:
		bar = run(text.Const("▎"), draw.Style{Ink: on.Modified})
	case markdown.Removed:
		bar = run(text.Const("▎"), draw.Style{Ink: on.Deleted})
	}
	saying := draw.Style{Ink: on.Modified}
	if at.Block < 0 {
		saying.Ink = on.Faint
	}

	room, gap, height := p.width-1, p.gapAbove(it), p.heightOf(i)
	rows, said := p.rowsIn(at), p.said(at)
	paint := mdrow.Painter{Pen: p.pen, Theme: p.theme}
	if at.Block >= 0 && r.Code != nil {
		code := r.Doc.Blocks[at.Block].Code
		paint.Code = func(n int) highlight.Lines { return r.Code(code[n]) }
	}
	out := make([]draw.Line, 0, to-from)
	var links draw.Places
	for n := from; n < to; n++ {
		beside := besideBlock(zones, i, n-gap, height-gap)
		if n < gap {
			out = append(out, p.pen.Fit(p.lead(false, p.theme.Plain, beside), room, p.theme.Plain.Ground))
			continue
		}
		var l draw.Line
		if k := n - gap; k < len(rows) {
			l = p.markDrawn(paint.Row(&r.Doc.Blocks[at.Block], rows[k], on), cursor)
			if from, to, ok := p.picked.In(int(it.a), k); ok {
				l = pick.Markdown(rows[k], 0).Invert(p.pen, l, 0, from, to)
			}
			for _, a := range mdrow.Links(p.pen, rows[k]) {
				dest, _ := a.Target.(string)
				a.X, a.Y = a.X+blockLead, n-from
				a.Target = rowTarget{row: p.stopIn(it), first: n, x: a.X, link: dest}
				links = append(links, a)
			}
		} else {
			l = run(said[k-len(rows)], saying)
		}
		l = draw.Join(p.lead(cursor && n == gap, on, beside), bar, draw.Blank(1, on.Ground), l)
		out = append(out, p.pen.Fit(l, room, on.Ground))
	}
	target := rowTarget{row: p.stopIn(it), first: from}
	all := draw.Place{W: room, H: to - from, Target: target}
	target.numbers = true // the marks are where the numbers of a line are
	marks := draw.Place{W: min(blockLead, room), H: to - from, Target: target}
	return out, append(draw.Places{all, marks}, links...)
}

// besideBlock is the line of a range beside row n of the rows of item i, which
// is below 0 in the gap above it. A range that is one row has none: the box
// below it tells enough.
func besideBlock(zones []zone, i, n, rows int) ranged {
	for _, z := range zones {
		if i < z.first || i > z.last {
			continue
		}
		starts, ends := i == z.first && n == 0, i == z.last && n == rows-1
		switch {
		case i == z.first && n < 0, starts && ends:
			continue
		case starts:
			return ranged{text.Const("╭"), z.strong}
		case ends:
			return ranged{text.Const("╰"), z.strong}
		}
		return ranged{text.Const("│"), z.strong}
	}
	return ranged{}
}
