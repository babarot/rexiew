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
	if it.kind == pairItem && it.b >= 0 {
		return int(it.b)
	}
	return int(it.a)
}

// goTo puts the cursor on a row and in sight.
func (p *Pane) goTo(row int) {
	p.cursor, p.within = row, 0
	p.follow(p.settings.ScrollOff)
}

// follow scrolls just enough to have the cursor's line in sight, with margin
// rows above and below it when they fit.
func (p *Pane) follow(margin int) {
	if !p.hasLines() || p.height <= 0 {
		return
	}
	i := int(p.itemOf[p.cursor])
	first, last := p.tops[i], p.tops[i+1]-1
	if p.within > 0 && p.heightOf(i) > p.height {
		first += p.within
		last = first
	}
	margin = min(max(margin, 0), (p.height-1)/2)
	if first-margin < p.top {
		p.top = first - margin
	}
	if last+margin >= p.top+p.height {
		p.top = last + margin - p.height + 1
	}
	// Of a line taller than the pane the start is seen first.
	p.scrollTo(min(p.top, first))
}

func (p *Pane) scrollTo(top int) { p.top = min(max(top, 0), max(p.total()-p.height, 0)) }

// anchor is what stays where it is when the rows around it change: the
// cursor's line when it is in sight, else the first line in sight.
type anchor struct {
	row    int // of the diff
	below  int // the row of the pane it is at
	skip   int // how many of its own rows are above that
	cursor bool
}

func (p *Pane) anchor() anchor {
	if len(p.items) == 0 {
		return anchor{}
	}
	at := p.tops[p.itemOf[p.cursor]] + p.within
	if at >= p.top && at < p.top+max(p.height, 1) {
		return anchor{row: p.cursor, below: at - p.top, skip: p.within, cursor: true}
	}
	i := p.itemAt(p.top)
	return anchor{row: p.rowOf(int32(i)), skip: p.top - p.tops[i]}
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

// restore scrolls to have a row back where it was. It may be in a fold now.
func (p *Pane) restore(at anchor) {
	if !p.hasLines() {
		return
	}
	// The cursor stands on the first row of a fold.
	i := p.itemOf[p.cursor]
	if it := p.items[i]; it.kind == foldItem {
		p.cursor = int(it.a)
	}
	if h := p.heightOf(int(i)); h > p.height {
		p.within = min(p.within, h-1)
	} else {
		p.within = 0
	}
	n := int(p.itemOf[at.row])
	p.scrollTo(p.tops[n] + min(at.skip, p.heightOf(n)-1) - at.below)
	if at.cursor {
		p.follow(0)
	}
}

// Down moves the cursor n lines down, or up when n is below 0. A fold is one
// line, and so are two side by side. At the first and the last line it stays
// where it is, in the middle of a tall one too.
func (p *Pane) Down(n int) {
	if !p.hasLines() {
		return
	}
	i := int(p.itemOf[p.cursor])
	to := min(max(i+n, 0), len(p.items)-1)
	if to == i {
		p.follow(p.settings.ScrollOff)
		return
	}
	p.goTo(p.rowOf(int32(to)))
}

// Page moves the cursor n screens down, or up when n is below 0. Two rows of
// the old screen stay in sight. A line taller than the pane is gone through
// before the next.
func (p *Pane) Page(n int) { p.jump(n * p.page()) }

// HalfPage moves the cursor by half of what Page does.
func (p *Pane) HalfPage(n int) { p.jump(n * ((p.page() + 1) / 2)) }

func (p *Pane) page() int { return max(p.height-2, 1) }

// jump moves the cursor by rows of the screen.
func (p *Pane) jump(rows int) {
	if !p.hasLines() || rows == 0 {
		return
	}
	i := int(p.itemOf[p.cursor])
	to := min(max(p.tops[i]+p.within+rows, 0), p.total()-1)
	j := p.itemAt(to)
	if j == i && p.heightOf(i) <= p.height {
		// All of the line is in sight, so there is nothing more of it to
		// go to.
		if rows > 0 {
			j = min(i+1, len(p.items)-1)
		} else {
			j = max(i-1, 0)
		}
		to = p.tops[j]
	}
	if j != i {
		p.cursor = p.rowOf(int32(j))
	}
	p.within = 0
	if p.heightOf(j) > p.height {
		p.within = to - p.tops[j]
	}
	p.follow(p.settings.ScrollOff)
}

// Start moves the cursor to the first line.
func (p *Pane) Start() {
	if p.hasLines() {
		p.goTo(p.rowOf(0))
	}
}

// End moves the cursor to the last line, and to its end.
func (p *Pane) End() {
	if !p.hasLines() {
		return
	}
	last := len(p.items) - 1
	p.cursor, p.within = p.rowOf(int32(last)), 0
	if h := p.heightOf(last); h > p.height {
		p.within = h - 1
	}
	p.follow(p.settings.ScrollOff)
}

// NextChange moves the cursor to the first line of the next run of changed
// lines, and reports whether there is one.
func (p *Pane) NextChange() bool {
	if !p.hasLines() {
		return false
	}
	i := p.nextChange(p.cursor)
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
	if !p.hasLines() {
		return false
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

func (p *Pane) startsChange(i int) bool {
	rows := p.content.Diff.Rows
	return rows[i].Kind != diff.Same && (i == 0 || rows[i-1].Kind == diff.Same)
}

// Scroll moves what is in sight n rows down, or up when n is below 0, and
// leaves the cursor where it is.
func (p *Pane) Scroll(n int) { p.scrollTo(p.top + n) }

// OpenFold opens the fold the cursor is on, with the cursor on the first line
// of it, and reports whether it was on one.
func (p *Pane) OpenFold() bool {
	c, ok := p.Cursor()
	if !ok || c.Folded == 0 {
		return false
	}
	p.open(c.Row)
	p.follow(p.settings.ScrollOff)
	return true
}

func (p *Pane) open(row int) {
	f := p.foldAt(row)
	rows := p.content.Diff.Rows
	l := lines{rows[f.start].Old, rows[f.end-1].Old}
	p.relayout(func() { p.opened = append(p.opened, l) })
}

// CloseFold folds the lines around the cursor again, with the cursor on the
// fold, and reports whether they had been opened.
func (p *Pane) CloseFold() bool {
	if !p.hasLines() {
		return false
	}
	f := p.foldAt(p.cursor)
	if f == nil || !f.open {
		return false
	}
	rows := p.content.Diff.Rows
	from, to := rows[f.start].Old, rows[f.end-1].Old
	p.relayout(func() {
		p.opened = slices.DeleteFunc(p.opened, func(l lines) bool { return l.from <= to && l.to >= from })
	})
	p.follow(p.settings.ScrollOff)
	return true
}

// Right opens the fold the cursor is on, else scrolls to the right. It
// reports false when it does neither because lines wrap.
func (p *Pane) Right() bool {
	if p.OpenFold() {
		return true
	}
	if p.settings.Wrap {
		return false
	}
	p.across = min(p.across+sideways, p.maxAcross())
	return true
}

// Left scrolls to the left, and once there is nothing at the left folds the
// lines around the cursor again. It reports false when it does neither because
// lines wrap.
func (p *Pane) Left() bool {
	if p.across == 0 && p.CloseFold() {
		return true
	}
	if p.settings.Wrap {
		return false
	}
	p.across = max(p.across-sideways, 0)
	return true
}

// What the places of the pane are. Only the pane makes them.
type (
	// rowTarget is a line. first is the row of it, of the screen, that is
	// first in the place.
	rowTarget struct{ row, first int }
	barTarget struct{}
)

// Pressed is what a press was on.
type Pressed uint8

const (
	OnNothing Pressed = iota // nothing of the pane
	OnLine                   // a line, which has the cursor now
	OnFold                   // a fold, which is open now
	OnBar                    // the scrollbar
)

// Press does what a press at a place of the last View asks for. The rows in
// sight stay where they are, but for a press on the scrollbar: the thumb goes
// there, and follows the mouse when each row it is dragged to is pressed.
func (p *Pane) Press(h draw.Hit) Pressed {
	if !p.hasLines() {
		return OnNothing
	}
	switch t := h.Target.(type) {
	case barTarget:
		p.scrollTo(p.bar().Press(h.Y))
		return OnBar
	case rowTarget:
		if t.row >= len(p.itemOf) { // of a file that was shown before
			return OnNothing
		}
		i := int(p.itemOf[t.row])
		p.cursor, p.within = t.row, 0
		if p.heightOf(i) > p.height {
			p.within = min(t.first+h.Y, p.heightOf(i)-1)
		}
		if p.items[i].kind == foldItem {
			p.cursor = int(p.items[i].a)
			p.open(p.cursor)
			return OnFold
		}
		return OnLine
	}
	return OnNothing
}

func (p *Pane) bar() draw.Bar { return draw.Bar{Top: p.top, Room: p.height, Total: p.total()} }
