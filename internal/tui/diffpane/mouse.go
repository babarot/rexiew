package diffpane

import "github.com/babarot/rexiew/internal/tui/draw"

// What the places of the pane are. Only the pane makes them.
type (
	// rowTarget is a line. first is the row of it, of the screen, that is
	// first in the place, and numbers tells that this is where the numbers
	// are.
	rowTarget struct {
		row, first int
		numbers    bool
		// x is the cell of the pane it starts at, and link where a link in it
		// goes.
		x    int
		link string
	}
	barTarget struct{}
	// boxTarget is the box of a comment, or of the one being written.
	boxTarget struct {
		id    string
		draft bool
		first int
	}
	// textTarget is the text being written, from row first of those in sight.
	textTarget   struct{ first int }
	buttonTarget struct {
		what button
		id   string // of the comment, for those on a box
	}
)

// Pressed is what a press was on, and what it asks for.
type Pressed uint8

const (
	OnNothing Pressed = iota // nothing of the pane
	OnLine                   // a line, which has the cursor now
	OnFold                   // a fold, which is open now
	OnBar                    // the scrollbar
	OnBox                    // the box of a comment, which has the cursor now
	OnText                   // the comment being written
	// Waits is a button that is to be pressed once more. It says so until
	// EndWait.
	Waits
	Cleared // the button that drops the lines chosen

	// These ask for what the pane does not do itself.

	Comments // write a comment on the lines that are Chosen
	Edits    // rewrite the comment that is Here
	Deletes  // delete the comment that is Here
	// Dismisses is for the comment that is OnSent.
	Dismisses
	Saves   // save what is written
	Cancels // drop what is written
	// Leaves is a press on anything else while a comment is being written.
	// Nothing was done: save what is written, or drop it when it has not
	// Changed, and press there again.
	Leaves
)

// mouse is what is remembered of the presses before.
type mouse struct {
	// last is the row that was pressed last, and opened tells that it was a
	// fold. The second press of two goes by them.
	last   int
	line   bool // last is one
	opened bool
	// clicked tells that a line was pressed, and offered that the button is
	// below it.
	clicked, offered bool
	// held is the row the mouse went down on in the numbers, on the old side
	// or the new.
	held          int
	holds         bool
	old, dragging bool
}

// Press does what a press of the mouse at a place of the last View asks for.
// soon tells that the press before was a moment ago, so that two on one line
// are a double click. The rows in sight stay where they are, but for a press on
// the scrollbar: the thumb goes there, and follows the mouse when each row it
// is dragged to is pressed.
//
// Drag is for the mouse moving while it is down, and Release for its release.
func (p *Pane) Press(h draw.Hit, soon bool) Pressed {
	if !p.hasLines() {
		return OnNothing
	}
	was, before := p.asking, p.mouse
	p.picked = picking{}
	p.mouse = mouse{offered: before.offered}
	if _, ok := h.Target.(barTarget); ok {
		p.scrollTo(p.bar().Press(h))
		return OnBar
	}
	if p.draft != nil {
		return p.pressWriting(h, was)
	}
	switch t := h.Target.(type) {
	case buttonTarget:
		return p.pressButton(t, was)
	case boxTarget:
		return p.pressBox(t, h.Y)
	case rowTarget:
		if t.row >= len(p.itemOf) { // of a file that was shown before
			break
		}
		return p.pressRow(t, h.X, h.Y, soon && before.line && before.last == t.row, before.opened)
	}
	p.still(p.unoffer)
	return OnNothing
}

// unoffer takes away what only stands until the next press.
func (p *Pane) unoffer() {
	if p.mouse.offered || p.asking != (question{}) {
		p.settle()
		p.place()
	}
}

// pressWriting is a press while a comment is being written.
func (p *Pane) pressWriting(h draw.Hit, was question) Pressed {
	t, button := h.Target.(buttonTarget)
	if button && t.what == cancelButton {
		if !p.Changed() || was.what == cancelButton {
			return Cancels
		}
		p.ask(question{what: cancelButton})
		return Waits
	}
	p.EndWait()
	switch t := h.Target.(type) {
	case buttonTarget:
		if t.what == saveButton {
			return Saves
		}
	case textTarget:
		p.draft.field.Press(h.X, t.first+h.Y)
		return OnText
	case boxTarget:
		if t.draft {
			return OnText
		}
	}
	return Leaves
}

func (p *Pane) pressButton(t buttonTarget, was question) Pressed {
	switch t.what {
	case commentButton:
		p.still(p.unoffer)
		return Comments
	case selectButton:
		p.still(func() {
			p.settle()
			p.choice = choice{how: ByMouse, diff: p.content.Diff, from: p.cursor, to: p.cursor, start: p.cursor, tapping: true}
			p.place()
		})
		return OnLine
	case clearButton:
		p.still(func() {
			p.settle()
			p.choice = choice{}
			p.place()
		})
		return Cleared
	}
	b := p.box(t.id)
	if b == nil {
		return OnNothing
	}
	p.toPressed(b.To, b.ID, 0)
	switch {
	case t.what == dismissButton:
		return Dismisses
	case t.what == editButton:
		return Edits
	case was == question{what: deleteButton, id: t.id}:
		return Deletes
	}
	p.still(func() {
		p.asking = question{what: deleteButton, id: t.id}
		p.place()
	})
	return Waits
}

// toPressed puts the cursor on what was pressed and takes away what stood
// until then, while that stays where it is on the screen. within is the row of
// it that was pressed.
func (p *Pane) toPressed(row int, box string, within int) {
	p.cursor, p.on, p.within = row, box, 0
	if h := p.heightOf(p.at()); h > p.sight() {
		p.within = min(within, h-1)
	}
	if box == "" {
		p.moveIn()
	}
	p.still(func() {
		again := p.mouse.offered || p.asking != (question{})
		p.settle()
		if box != "" || p.choice.how == ByMouse && !p.choice.tapping {
			again = again || p.choice.how == ByMouse
			p.choice = choice{}
		}
		if again {
			p.place()
		}
	})
}

func (p *Pane) pressBox(t boxTarget, y int) Pressed {
	b := p.box(t.id)
	if b == nil {
		return OnNothing
	}
	was := p.on
	p.toPressed(b.To, b.ID, t.first+y)
	switch {
	case was != t.id:
	case b.Sent != nil:
		p.still(p.toggle)
	default:
		return Edits
	}
	return OnBox
}

func (p *Pane) pressRow(t rowTarget, x, y int, again, opened bool) Pressed {
	at, fold := t.row, p.hidden(t.row)
	if fold != nil {
		t.row = fold.start
	}
	p.toPressed(t.row, "", t.first+y)
	p.mouse.last, p.mouse.line = t.row, true
	switch {
	case fold != nil:
		p.mouse.opened = true
		p.still(func() { p.openRows(fold) })
		return OnFold
	case again && opened: // a double click on a fold only opens it
		return OnLine
	case again:
		p.still(func() {
			p.choice = choice{}
			p.place()
		})
		return Comments
	case p.choice.tapping:
		p.still(func() {
			p.choice.from, p.choice.to = p.over(p.choice.start, t.row)
			p.place()
		})
		return OnLine
	}
	// Below a link the buttons would only be in the way of its second press.
	p.mouse.clicked = p.choice.how == ByCursor && t.link == ""
	switch {
	case p.narrow:
	case t.numbers:
		p.mouse.holds, p.mouse.held = true, t.row
		p.mouse.old = p.split && p.content.Diff.Rows[t.row].New == 0
	default:
		p.pickFrom(at, t.first+y, t.x+x)
	}
	return OnLine
}

// Drag is for the mouse at a cell of the pane with its button down, also outside
// of it. When it went down on the numbers of a line, the lines from there to the
// mouse are chosen, and when it went down on the text, the characters. Past the
// edge this scrolls by a row, and more is true for as long as it can: call it
// again a moment later then, though the mouse did not move.
func (p *Pane) Drag(x, y int) (more bool) {
	m := &p.mouse
	if !m.holds && !p.picked.Held() || !p.free() || p.height <= 0 {
		return false
	}
	switch {
	case y < p.around.Covered:
		p.Scroll(-1)
		more = p.top > p.lowest()
	case y >= p.height:
		p.Scroll(1)
		more = p.top < p.highest()
	}
	if p.picked.Held() {
		p.pickTo(x, y)
		return more
	}
	row := p.lineNear(p.top+min(max(y, p.around.Covered), p.height-1), m.old)
	if row == m.held && !m.dragging {
		return more
	}
	m.dragging, m.clicked = true, false
	from, to := p.over(m.held, row)
	p.choice = choice{how: ByMouse, diff: p.content.Diff, from: from, to: to, start: m.held}
	p.cursor, p.within, p.on = row, 0, ""
	return more
}

// lineNear is the row of the diff at a row of the screen, or of the line above
// it where there is none.
func (p *Pane) lineNear(at int, old bool) int {
	i := p.itemAt(min(at, p.total()-1))
	for p.items[i].kind == boxItem || p.items[i].kind == offerItem {
		i--
	}
	if it := p.items[i]; old && it.kind == pairItem && it.a >= 0 {
		return int(it.a)
	}
	return p.rowOf(int32(i))
}

// Release is for the release of the mouse. Below the line that was pressed, or
// the lines that were chosen, it puts what can be done with them, in sight.
func (p *Pane) Release() {
	p.Unpick()
	m := p.mouse
	p.mouse.holds, p.mouse.dragging, p.mouse.clicked = false, false, false
	if !p.free() || !m.clicked && !m.dragging {
		return
	}
	p.mouse.offered = m.clicked
	p.still(p.place)
	if n, ok := p.offerBelow(); ok {
		at := p.tops[p.itemOfLine(n)+1]
		p.scrollTo(max(min(p.top, at-p.around.Covered), at-p.height+1))
	}
}

// offerBelow is the line that the buttons for it are below, if any.
func (p *Pane) offerBelow() (line int, ok bool) {
	switch {
	case !p.free() || p.mouse.dragging:
		return 0, false
	case p.choice.how == ByMouse:
		from, to, ok := p.chosen()
		if !ok {
			return 0, false
		}
		_, last := p.drawnOn(from, to)
		return last, true
	}
	return int(p.lineOf[p.cursor]), p.mouse.offered
}

// itemOfLine is the item that line n is.
func (p *Pane) itemOfLine(n int) int {
	row := p.lines[n].a
	if row < 0 {
		row = p.lines[n].b
	}
	return int(p.itemOf[row])
}
