// Package prpane is the pull request on the screen: one text with all that was
// written in it, and beside that what the forge keeps about it. On a narrow
// screen there is no room for the second, which is folded into the text, and a
// list of the parts of the text can be opened over it.
//
// It is no program of its own. The screen gives it a pull request made ready
// with Prepare and the sizes of its panes, calls the method a key or the
// mouse asks for, and draws what the views give. It opens nothing and reads
// nothing. But for Prepare it is not for several goroutines at once.
//
// All it shows was written by others, who can say anything in it. Their text
// always stands behind a bar at its left, which nothing of rexiew's own has, so
// that a comment cannot pass for a part of the screen. In a box it is set in
// instead: what begins at the edge is of rexiew. A name or a title beside words of
// rexiew has one row, is cut in it, and has another color.
package prpane

import (
	"maps"
	"time"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// Pane is all of them. Make one with New.
type Pane struct {
	pen   draw.Pen
	theme *theme.Theme
	now   time.Time

	ready *Ready // nil without a pull request
	// trouble is why what is shown may be out of date, and empty when it is not.
	trouble text.Line
	quoted  map[string]bool

	// chosen is the item that keys are for, in ready.items.
	chosen int

	list list
	body body
	info info
}

// New makes a Pane with no pull request and no size.
func New(t *theme.Theme) *Pane {
	p := &Pane{theme: t, quoted: map[string]bool{}}
	p.reset()
	return p
}

func (p *Pane) reset() {
	p.chosen = 0
	p.list.cursor, p.list.sight, p.list.waiting = 0, draw.Sight{}, ""
	p.list.folded = map[fold]bool{passed: true, resolved: true, informed: true}
	p.body.open, p.body.long = map[string]bool{}, map[string]bool{}
	p.body.at, p.body.lines = anchor{}, nil // it begins at the top
	p.body.again, p.body.pressed = -1, -1
	p.info.top = 0
}

// SetTheme changes the colors.
func (p *Pane) SetTheme(t *theme.Theme) {
	p.theme = t
	p.redo()
}

// SetPen changes how text is measured.
func (p *Pane) SetPen(pen draw.Pen) {
	p.pen = pen
	p.redo()
}

// SetNow tells the time, which ages are counted from.
func (p *Pane) SetNow(now time.Time) {
	if !now.Truncate(time.Minute).Equal(p.now.Truncate(time.Minute)) {
		p.now = now
		p.redo()
	}
}

// SetTrouble tells why the pull request may not be what it is now, or that it
// is, with an empty line.
func (p *Pane) SetTrouble(why text.Line) {
	if why != p.trouble {
		p.trouble = why
		p.redo()
	}
}

// SetQuoted gives the IDs of the items that a comment of the user quotes. The map
// is not to be changed afterwards.
func (p *Pane) SetQuoted(ids map[string]bool) {
	same := maps.Equal(ids, p.quoted)
	p.quoted = ids
	if !same { // the buttons tell
		p.redo()
	}
}

// Set shows a pull request, and nil none. When it is the one from before, read
// again, everything stays where it was: what is chosen, what is folded, and the
// text in sight. In place of an item that is gone comes the one after it.
func (p *Pane) Set(r *Ready) {
	was, at := p.ready, p.chosen
	p.redo()
	row := p.rowAt()
	p.ready = r
	if r == nil {
		p.list.rows, p.body.spans = nil, nil
		return
	}
	if was == nil {
		was = p.list.last
	}
	p.list.last = r
	if was == nil || was.PR.Forge != r.PR.Forge || was.PR.Number != r.PR.Number || was.PR.URL != r.PR.URL {
		p.reset()
		p.layoutList()
		return
	}
	if at < len(was.items) {
		p.chosen = follow(was.items, at, r.items)
	}
	p.layoutList()
	p.toRow(row)
}

// follow is where the item at of was is in now, or the first one after it that is
// still there, or else the last.
func follow(was []Item, at int, now []Item) int {
	in := make(map[string]int, len(now))
	for i, n := range now {
		in[n.ID] = i
	}
	for _, i := range was[at:] {
		if n, ok := in[i.ID]; ok {
			return n
		}
	}
	return len(now) - 1
}

// Chosen is the item that keys are for, and false without a pull request.
func (p *Pane) Chosen() (Item, bool) {
	if p.ready == nil {
		return Item{}, false
	}
	return p.ready.items[p.chosen], true
}

// Title is the title of the pane with the text.
func (p *Pane) Title() []draw.Run {
	in := p.theme.Plain
	return p.numbered(draw.Style{Ink: in.Name, Ground: in.Ground, Bold: true})
}

// ListTitle is the title of the popup with the list, which has the color of its
// frame.
func (p *Pane) ListTitle() []draw.Run {
	in := p.theme.Plain
	return p.numbered(draw.Style{Ink: in.Frame, Ground: in.Ground, Bold: true})
}

func (p *Pane) numbered(s draw.Style) []draw.Run {
	t := text.Const("PR")
	if p.ready != nil {
		t = text.Concat(t, text.Const(" #"), text.Int(p.ready.PR.Number))
	}
	return []draw.Run{{Text: t, Style: s}}
}

// Did is what a key or a press did.
type Did uint8

const (
	Nothing  Did = iota
	Toggled      // something is folded now, or no longer
	Showed       // an item of the popup is chosen now, or was already
	Again        // a row was pressed a second time in the text
	Waits        // an item of the popup waits for the second press
	Scrolled     // the scrollbar moved the rows

	// These are for the caller to do, with the item that is chosen now.
	Jumps   // go to the lines of a thread
	Quotes  // quote it in a comment
	Browses // open it in the browser

	Leads    // open the address that Leading tells
	Compares // show all that the pull request changes
)

// barTarget is a scrollbar.
type barTarget struct{}
