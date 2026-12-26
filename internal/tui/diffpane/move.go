package diffpane

import (
	"slices"

	"github.com/babarot/rexiew/internal/diff"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// rowOf is the row of the diff the cursor is on when it steps onto item i:
// the new one of two.
func (p *Pane) rowOf(i int32) int {
	it := p.items[i]
	switch {
	case it.kind == pairItem && it.b >= 0:
		return int(it.b)
	case it.kind == blockItem:
		return p.stopIn(it)
	}
	return int(it.a)
}

// goTo puts the cursor on a row and in sight.
func (p *Pane) goTo(row int) {
	p.cursor, p.within, p.on = row, 0, ""
	p.follow(p.settings.ScrollOff)
}

// step puts the cursor on item i, a line or a box, but does not scroll.
func (p *Pane) step(i int) {
	p.within, p.on = 0, ""
	if it := p.items[i]; it.kind == boxItem {
		b := &p.boxes[it.a]
		p.cursor, p.on = b.To, b.ID
		return
	}
	p.cursor = p.rowOf(int32(i))
}

// stops reports whether the cursor can be on item i. While lines are chosen it
// goes from line to line.
func (p *Pane) stops(i int) bool {
	switch p.items[i].kind {
	case offerItem:
		return false
	case boxItem:
		return p.choice.how == ByCursor
	}
	return true
}

// stopNear is the item for the cursor at i, or the next one in the direction
// of by, or when there is none the last one before it.
func (p *Pane) stopNear(i, by int) int {
	i = min(max(i, 0), len(p.items)-1)
	for j := i; j >= 0 && j < len(p.items); j += by {
		if p.stops(j) {
			return j
		}
	}
	for !p.stops(i) { // there is a line at least
		i -= by
	}
	return i
}

// follow scrolls just enough to have the cursor's line in sight, with margin
// rows above and below it when they fit. When a comment is being written, that
// is all of its box and the line it is on.
func (p *Pane) follow(margin int) {
	if !p.hasLines() || p.height <= 0 {
		return
	}
	i := p.at()
	first, last := p.tops[i], p.tops[i+1]-1
	if b := p.draftBox(); b != nil {
		first, last = p.withText(b)
	} else if p.within > 0 && p.heightOf(i) > p.sight() {
		first += p.within
		last = first
	}
	margin = min(max(margin, 0), (p.sight()-1)/2)
	// What is above the file is no context of its first lines.
	if above := max(first-margin, 0); above < p.seen() {
		p.top = above - p.around.Covered
	}
	if last+margin >= p.top+p.height {
		p.top = last + margin - p.height + 1
	}
	// Of a line taller than the pane the start is seen first.
	p.scrollTo(min(p.top, first-p.around.Covered))
}

// withText is the rows of the screen to have in sight while one writes: as
// much of the line and the box as there is room for, and always the cursor in
// the text.
func (p *Pane) withText(b *box) (first, last int) {
	top, text := p.tops[b.item], p.textRow(b)
	last = p.tops[b.item+1] - 1
	for _, first := range [3]int{p.tops[b.last], top - 1, top} {
		if last-first < p.sight() {
			return first, last
		}
	}
	return text, text
}

// textRow is the row of the screen that the cursor in the text is in.
func (p *Pane) textRow(b *box) int {
	_, y := p.draft.field.Cursor()
	return p.tops[b.item] + 1 + y
}

func (p *Pane) scrollTo(top int) { p.top = min(max(top, p.lowest()), p.highest()) }

// anchor is what stays where it is when the rows around it change: what the
// cursor is on when it is in sight, else the first line or box in sight.
type anchor struct {
	row    int // of the diff
	below  int // the row of the pane it is at, which can be above its first
	skip   int // how many of its own rows are above that
	cursor bool

	// box is the comment whose box it is, if any, and text tells that it is
	// the cursor in the text being written. When they are gone, it is the line
	// they were on, which was at row line of the pane.
	box  string
	text bool
	line int
}

func (p *Pane) anchor() anchor {
	if len(p.items) == 0 {
		return anchor{}
	}
	inSight := func(at int) bool { return at >= p.seen() && at < p.top+max(p.height, 1) }
	lineOf := func(row int) int { return p.tops[p.itemOf[row]] - p.top }
	if b := p.draftBox(); b != nil {
		if at := p.textRow(b); inSight(at) {
			return anchor{row: b.To, below: at - p.top, cursor: true, text: true, line: lineOf(b.To)}
		}
	} else if at := p.tops[p.at()] + p.within; inSight(at) {
		return anchor{row: p.cursor, below: at - p.top, skip: p.within, cursor: true, box: p.on, line: lineOf(p.cursor)}
	}
	i := p.itemAt(p.seen())
	switch it := p.items[i]; it.kind {
	case boxItem:
		b := &p.boxes[it.a]
		if b.draft {
			return anchor{row: b.To, below: lineOf(b.To)}
		}
		return anchor{row: b.To, below: p.around.Covered, skip: p.seen() - p.tops[i], box: b.ID, line: lineOf(b.To)}
	case offerItem:
		i--
		return anchor{row: p.rowOf(int32(i)), below: p.tops[i] - p.top}
	}
	return anchor{row: p.rowOf(int32(i)), below: p.around.Covered, skip: p.seen() - p.tops[i]}
}

// keepPlace makes a change that moves the rows of the screen, and scrolls so
// that the reader stays at the same line.
func (p *Pane) keepPlace(change func()) {
	at, seen := p.anchor(), p.height > 0
	change()
	p.restore(at)
	if !seen { // there was no place on the screen to keep
		p.follow(p.settings.ScrollOff)
	}
}

// relayout is keepPlace for a change after which the file is laid out anew.
func (p *Pane) relayout(change func()) {
	p.keepPlace(func() {
		change()
		p.build()
	})
}

// still is keepPlace for what a press does: it does not scroll to have more of
// the line in sight.
func (p *Pane) still(change func()) {
	at := p.anchor()
	at.cursor = false
	change()
	p.restore(at)
}

// restore scrolls to have a row back where it was. It may be in a fold now.
func (p *Pane) restore(at anchor) {
	if !p.hasLines() {
		return
	}
	// The cursor stands on the first row of a fold.
	if it := p.items[p.itemOf[p.cursor]]; it.kind == foldItem {
		p.cursor = int(it.a)
	}
	if h := p.heightOf(p.at()); h > p.sight() {
		p.within = min(p.within, h-1)
	} else {
		p.within = 0
	}
	draft, saved := p.draftBox(), p.box(at.box)
	switch {
	case at.text && draft != nil:
		p.scrollTo(p.textRow(draft) - at.below)
	case at.box != "" && saved != nil:
		p.scrollTo(p.tops[saved.item] + min(at.skip, p.heightOf(saved.item)-1) - at.below)
	default:
		if at.text || at.box != "" {
			at.below, at.skip = at.line, 0
		}
		n := int(p.itemOf[at.row])
		p.scrollTo(p.tops[n] + min(at.skip, p.heightOf(n)-1) - at.below)
	}
	if at.cursor {
		p.follow(0)
	}
}

// Down moves the cursor n lines down, or up when n is below 0. A fold is one
// line, and so are two side by side, of which it goes to the new one, and the
// box of a comment. At the first and the last line it stays where it is, in the
// middle of a tall one too.
func (p *Pane) Down(n int) { p.Steps(n) }

// Steps is Down, and gives how many of the steps there was no line for.
func (p *Pane) Steps(n int) (left int) {
	if !p.ready() {
		return 0
	}
	at := p.at()
	by := 1
	if n < 0 {
		by, n = -1, -n
	}
	to := at
	for i := at + by; n > 0 && i >= 0 && i < len(p.items); i += by {
		if p.stops(i) {
			to = i
			n--
		}
	}
	if to != at {
		p.step(to)
	}
	p.follow(p.settings.ScrollOff)
	return n
}

// Page moves the cursor n screens down, or up when n is below 0. Two rows of
// the old screen stay in sight. A line taller than the pane is gone through
// before the next.
func (p *Pane) Page(n int) { p.jump(n * p.page()) }

// HalfPage moves the cursor by half of what Page does.
func (p *Pane) HalfPage(n int) { p.jump(n * ((p.page() + 1) / 2)) }

func (p *Pane) page() int { return max(p.sight()-2, 1) }

// jump moves the cursor by rows of the screen.
func (p *Pane) jump(rows int) {
	if !p.ready() || rows == 0 {
		return
	}
	by := 1
	if rows < 0 {
		by = -1
	}
	i := p.at()
	to := min(max(p.tops[i]+p.within+rows, 0), p.total()-1)
	j := p.itemAt(to)
	if j == i && p.heightOf(i) <= p.sight() {
		// All of the line is in sight, so there is nothing more of it to
		// go to.
		j = i + by
	}
	if n := p.stopNear(j, by); n != j || j != p.itemAt(to) {
		j, to = n, p.tops[n]
	}
	if j != i {
		p.step(j)
	}
	p.within = 0
	if p.heightOf(j) > p.sight() {
		p.within = to - p.tops[j]
	}
	p.moveIn()
	p.follow(p.settings.ScrollOff)
}

// Start moves the cursor to the first line.
func (p *Pane) Start() {
	if p.ready() {
		p.goTo(p.rowOf(0))
	}
}

// NextChange moves the cursor to the first line of the next run of changed
// lines, and reports whether there is one.
func (p *Pane) NextChange() bool {
	if !p.ready() {
		return false
	}
	i := p.nextChange(p.cursor)
	if p.blocks != nil {
		i = p.changeFrom(int(p.lineOf[p.cursor])+1, 1)
	}
	if i < 0 {
		return false
	}
	p.goTo(i)
	return true
}

// nextChange is the first row after row that starts a run of changes, or -1.
func (p *Pane) nextChange(row int) int {
	for i := row + 1; i < len(p.content.Diff.Rows); i++ {
		if p.startsChange(i) {
			return i
		}
	}
	return -1
}

// PrevChange moves the cursor to the first line of the run of changed lines
// before the cursor, or of the one it is in, and reports whether there is one.
func (p *Pane) PrevChange() bool {
	if !p.ready() {
		return false
	}
	if p.blocks != nil {
		i := p.changeFrom(int(p.lineOf[p.cursor])-1, -1)
		if i >= 0 {
			p.goTo(i)
		}
		return i >= 0
	}
	from := p.cursor
	if it := p.items[p.itemOf[from]]; it.kind == pairItem && it.a >= 0 {
		from = int(it.a) // the start of the run can be beside the cursor
	}
	for i := from - 1; i >= 0; i-- {
		if p.startsChange(i) {
			p.goTo(i)
			return true
		}
	}
	return false
}

// FirstChange moves the cursor to the first run of changed lines of all, and
// reports whether there is any.
func (p *Pane) FirstChange() bool {
	if !p.ready() {
		return false
	}
	if p.blocks != nil {
		return p.toChange(p.changeFrom(0, 1))
	}
	return p.toChange(p.nextChange(-1))
}

// LastChange is FirstChange for the last one.
func (p *Pane) LastChange() bool {
	if !p.ready() {
		return false
	}
	if p.blocks != nil {
		return p.toChange(p.changeFrom(len(p.lines)-1, -1))
	}
	i := len(p.content.Diff.Rows) - 1
	for i >= 0 && !p.startsChange(i) {
		i--
	}
	return p.toChange(i)
}

func (p *Pane) toChange(row int) bool {
	if row >= 0 {
		p.goTo(row)
	}
	return row >= 0
}

func (p *Pane) startsChange(i int) bool {
	rows := p.content.Diff.Rows
	return rows[i].Kind != diff.Same && (i == 0 || rows[i-1].Kind == diff.Same)
}

// Scroll moves what is in sight n rows down, or up when n is below 0, and
// leaves the cursor where it is.
func (p *Pane) Scroll(n int) { p.scrollTo(p.top + n) }

// AllInSight reports whether there is nothing to scroll.
func (p *Pane) AllInSight() bool { return p.total() <= p.height }

// OpenFold opens the fold the cursor is on, with the cursor on the first line
// of it, and reports whether it was on one.
func (p *Pane) OpenFold() bool {
	c, ok := p.Cursor()
	if !ok || c.Folded == 0 || !p.ready() {
		return false
	}
	p.open(c.Row)
	p.follow(p.settings.ScrollOff)
	return true
}

func (p *Pane) open(row int) {
	f := p.foldAt(row)
	p.keepPlace(func() { p.openRows(f) })
}

// openRows lays the file out with a fold open.
func (p *Pane) openRows(f *fold) {
	rows := p.content.Diff.Rows
	p.opened = append(p.opened, lines{rows[f.start].Old, rows[f.end-1].Old})
	p.build()
}

// CloseFold folds the lines around the cursor again, with the cursor on the
// fold. It has Held them when a comment is on any of them, since a comment is
// always in sight, and Nothing when they had not been opened. Lines being
// chosen there are not any more.
func (p *Pane) CloseFold() Step {
	if !p.ready() {
		return Nothing
	}
	f := p.foldAt(p.cursor)
	switch {
	case f == nil || !f.open:
		return Nothing
	case p.touches(f.start, f.end):
		return Held
	}
	rows := p.content.Diff.Rows
	from, to := rows[f.start].Old, rows[f.end-1].Old
	p.relayout(func() {
		p.choice = choice{}
		p.opened = slices.DeleteFunc(p.opened, func(l lines) bool { return l.from <= to && l.to >= from })
	})
	p.follow(p.settings.ScrollOff)
	return Went
}

// Step is what a step to the left or the right did.
type Step uint8

const (
	Nothing Step = iota // there is nothing to go to, since lines wrap
	Went
	Held // the lines stay open, since a comment is on them
)

// Right opens the fold the cursor is on, or goes from the old side of a changed
// line back to the new one, and else scrolls to the right.
func (p *Pane) Right() Step {
	p.Dismiss()
	if p.blocks != nil { // it always wraps
		return Nothing
	}
	if p.OpenFold() {
		return Went
	}
	if old, now, ok := p.sides(); ok && p.cursor == old {
		p.goTo(now)
		return Went
	}
	if p.settings.Wrap {
		return Nothing
	}
	p.across = min(p.across+sideways, p.maxAcross())
	return Went
}

// Left scrolls to the left. Once there is nothing at the left it folds the
// lines around the cursor again, or goes to the old side of a changed line when
// the two are side by side.
func (p *Pane) Left() Step {
	p.Dismiss()
	if p.blocks != nil {
		return Nothing
	}
	if p.across == 0 {
		if s := p.CloseFold(); s != Nothing {
			return s
		}
		if old, now, ok := p.sides(); ok && p.cursor == now {
			p.goTo(old)
			return Went
		}
	}
	if p.settings.Wrap {
		return Nothing
	}
	p.across = max(p.across-sideways, 0)
	return Went
}

// sides is the old and the new row that are beside each other where the cursor
// is, and false when it is not on a line with two.
func (p *Pane) sides() (old, now int, ok bool) {
	if !p.free() || p.on != "" {
		return 0, 0, false
	}
	it := p.items[p.itemOf[p.cursor]]
	return int(it.a), int(it.b), it.twoSided()
}

// twoSided reports whether the two sides of an item are two rows.
func (it item) twoSided() bool { return it.kind == pairItem && it.a >= 0 && it.b >= 0 && it.a != it.b }

func (p *Pane) bar() draw.Bar { return draw.Bar{Top: p.top, Room: p.height, Total: p.total()} }
