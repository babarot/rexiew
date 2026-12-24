// Package prpane is the pull request on the screen: the list of its parts, and
// the text of the one that is chosen, or on a narrow screen the text of all.
//
// It is no program of its own. The screen gives it a pull request made ready
// with Prepare and the sizes of the two panes, calls the method a key or the
// mouse asks for, and draws what the two views give. It opens nothing and reads
// nothing. But for Prepare it is not for several goroutines at once.
//
// All it shows was written by others, who can say anything in it. Their text
// always stands behind a bar at its left, which nothing of rexiew's own has, so
// that a comment cannot pass for a part of the screen. In a box it is set in
// instead: what begins at the edge is of rexiew.
package prpane

import (
	"maps"
	"time"

	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// Pane is both panes. Make one with New.
type Pane struct {
	pen   draw.Pen
	theme *theme.Theme
	now   time.Time

	ready *Ready // nil without a pull request
	// trouble is why what is shown may be out of date, and empty when it is not.
	trouble text.Line
	quoted  map[string]bool

	// chosen is the item whose text is shown, in ready.items.
	chosen int

	list list
	body body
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
	p.list.folded = map[fold]bool{passed: true, resolved: true}
	p.body.open, p.body.left = map[string]bool{}, map[string]anchor{}
	p.body.long, p.body.goal = map[string]bool{}, noFold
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
	if !same && p.body.narrow { // its buttons tell
		p.redo()
	}
}

// Set shows a pull request, and nil none. When it is the one from before, read
// again, everything stays where it was: what is chosen, what is folded, and the
// text in sight. In place of an item that is gone comes the one after it.
func (p *Pane) Set(r *Ready) {
	was, at := p.ready, p.chosen
	p.keepPlace()
	p.body.lines = nil // they are of the item chosen before
	row := p.rowAt()
	p.ready = r
	if r == nil {
		p.list.rows = nil
		p.redo()
		return
	}
	if was == nil {
		was = p.list.last
	}
	p.list.last = r
	if was == nil || was.PR.Forge != r.PR.Forge || was.PR.Number != r.PR.Number || was.PR.URL != r.PR.URL {
		p.reset()
		p.layoutList()
		p.redo()
		return
	}
	if at < len(was.items) {
		p.chosen = follow(was.items, at, r.items)
		if was.items[at].ID != r.items[p.chosen].ID {
			p.Unpick()
		}
	}
	p.layoutList()
	p.toRow(row)
	p.redo()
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

// Chosen is the item whose text is shown, and false without a pull request.
func (p *Pane) Chosen() (Item, bool) {
	if p.ready == nil {
		return Item{}, false
	}
	return p.ready.items[p.chosen], true
}

func (p *Pane) choose(item int) {
	if p.body.narrow {
		p.toItem(item)
		return
	}
	if item != p.chosen {
		p.keepPlace()
		p.body.lines = nil // or they would tell the place in the next item
		p.Unpick()
		p.chosen = item
	}
}

// Name is the chosen item in a few words, for a title.
func (p *Pane) Name() text.Line {
	i, ok := p.Chosen()
	if !ok {
		return text.Line{}
	}
	switch i.Kind {
	case Check:
		return i.Check.Name
	case Thread:
		return where(i.Thread, true)
	case Comment:
		return i.Comment.Author
	case Review:
		return i.Review.Author
	}
	return text.Const("description")
}

// Title is the title of the pane with the text.
func (p *Pane) Title() []draw.Run {
	in := p.theme.Plain
	return []draw.Run{{Text: p.Name(), Style: draw.Style{Ink: in.Name, Ground: in.Ground, Bold: true}}}
}

// ListTitle is the title of the list.
func (p *Pane) ListTitle() []draw.Run {
	in := p.theme.Plain
	style := draw.Style{Ink: in.Heading, Ground: in.Ground, Bold: true}
	if p.list.flat { // a popup has its title in the color of its frame
		style.Ink = in.Frame
	}
	out := []draw.Run{{Text: text.Const("PR"), Style: style}}
	if p.ready != nil {
		style.Ink = in.Faint
		out = append(out, draw.Run{Text: text.Concat(text.Const(" #"), text.Int(p.ready.PR.Number)), Style: style})
	}
	return out
}

// Did is what a key or a press did.
type Did uint8

const (
	Nothing  Did = iota
	Toggled      // something is folded now, or no longer
	Showed       // an item is chosen now, or was already
	Again        // an item was pressed that was chosen already
	Waits        // an item of the popup waits for the second press
	Scrolled     // the scrollbar moved the rows

	// These are for the caller to do, with the item that is chosen now.
	Jumps   // go to the lines of a thread
	Quotes  // quote it in a comment
	Browses // open it in the browser
)

// barTarget is a scrollbar.
type barTarget struct{}
