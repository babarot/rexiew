package diffpane

import "github.com/babarot/rexiew/internal/diff"

// How tells how the lines for a comment were chosen.
type How uint8

const (
	ByCursor  How = iota // not at all: it is the line the cursor is on
	Stretched            // they go from a line to the cursor, wherever it goes
	Added                // they were added one after another
	ByMouse              // the mouse chose them
)

// choice is the lines being chosen, as rows of the diff.
type choice struct {
	how      How
	diff     *diff.Diff // what the rows are of
	from, to int
	// start is the row the choice began at. One that is stretched goes from
	// there to the cursor, and from and to are not used.
	start int
	// tapping tells that the next line pressed is the other end.
	tapping bool
}

// Chosen is the lines that a comment would be on.
type Chosen struct {
	// From and To are the first and the last row, in Diff.Rows. There can be
	// lines between them that are folded away, which Folded tells.
	From, To int
	Lines    int // how many are in sight, without those
	How      How
}

// Choosing reports whether lines are chosen, and not only the one of the cursor.
func (p *Pane) Choosing() bool { return p.choice.how != ByCursor }

// Chosen is the lines a comment is asked for on: those chosen, else the line
// of the cursor. It is false where there is none, as on a fold and on the box
// of a comment.
func (p *Pane) Chosen() (Chosen, bool) {
	if !p.hasLines() {
		return Chosen{}, false
	}
	if p.choice.how == ByCursor {
		ok := p.on == "" && p.hidden(p.cursor) == nil
		from, to := p.reach(p.cursor)
		return Chosen{From: from, To: to, Lines: to - from + 1}, ok
	}
	from, to, ok := p.chosen()
	if !ok {
		return Chosen{}, false
	}
	c := Chosen{From: from, To: to, Lines: to - from + 1, How: p.choice.how}
	for _, f := range p.folds {
		if !f.open && f.start >= from && f.end-1 <= to {
			c.Lines -= f.end - f.start
		}
	}
	return c, true
}

// Folded reports whether a row of Diff.Rows is folded away now.
func (p *Pane) Folded(row int) bool { return p.hidden(row) != nil }

// chosen is the rows of the choice, without what is folded away at its ends.
func (p *Pane) chosen() (from, to int, ok bool) {
	switch p.choice.how {
	case ByCursor:
		return 0, 0, false
	case Stretched:
		from, to = p.over(p.choice.start, p.cursor)
	default:
		from, to = p.choice.from, p.choice.to
	}
	from, _ = p.reach(from)
	_, to = p.reach(to)
	for from <= to {
		f := p.hidden(from)
		if f == nil {
			break
		}
		from = f.end
	}
	for to >= from {
		f := p.hidden(to)
		if f == nil {
			break
		}
		to = f.start - 1
	}
	return from, to, from <= to
}

// over is the rows from one to another, with all of a fold that either is in.
func (p *Pane) over(a, b int) (from, to int) {
	from, to = min(a, b), max(a, b)
	if f := p.hidden(from); f != nil {
		from = f.start
	}
	if f := p.hidden(to); f != nil {
		to = f.end - 1
	}
	return from, to
}

// Did is what a key that chooses lines did.
type Did uint8

const (
	NothingHere Did = iota // there is no line to choose here
	Choosing
	Dropped // no line is chosen any more
)

// Stretch starts to choose lines from the cursor on, or on from where lines
// chosen otherwise start. When they are stretched already it drops the choice.
func (p *Pane) Stretch() Did {
	if !p.ready() {
		return NothingHere
	}
	switch from, _, ok := p.chosen(); {
	case p.choice.how == Stretched:
		p.setChoice(choice{})
		return Dropped
	case p.on == "" && p.hidden(p.cursor) != nil:
		return NothingHere
	case ok:
		p.setChoice(choice{how: Stretched, start: from})
	default:
		p.setChoice(choice{how: Stretched, start: p.cursor})
	}
	return Choosing
}

// Add adds the cursor's line to those chosen, with all lines between, and goes
// a line down. A line that was added before is taken out again: at the start
// or the end of the lines it alone, and else with all below it.
func (p *Pane) Add() Did {
	if !p.ready() {
		return NothingHere
	}
	from, to, some := p.chosen()
	if !some && p.on == "" && p.hidden(p.cursor) != nil {
		return NothingHere
	}
	did := Choosing
	at, _ := p.reach(p.cursor)
	switch in := some && at >= from && at <= to; {
	case !some:
		p.setChoice(choice{how: Added, from: p.cursor, to: p.cursor})
	case !in || p.choice.how == Stretched:
		from, to = p.over(from, to)
		a, b := p.over(p.cursor, p.cursor)
		p.setChoice(choice{how: Added, from: min(from, a), to: max(to, b)})
	default:
		// Side by side the rows of a line are not beside each other, so
		// these go on until they are on another line.
		here := p.lineOf[p.cursor]
		if at == from {
			for from <= to && p.lineOf[from] <= here {
				from++
			}
		} else {
			for to = at - 1; to >= from && p.lineOf[to] >= here; {
				to--
			}
		}
		next := choice{how: Added, from: from, to: to}
		if from > to {
			next, did = choice{}, Dropped
		}
		p.setChoice(next)
	}
	p.Down(1)
	return did
}

// ClearChoice drops the lines chosen, and reports whether there were any.
func (p *Pane) ClearChoice() bool {
	if p.choice.how == ByCursor {
		return false
	}
	p.Dismiss()
	p.setChoice(choice{})
	return true
}

// setChoice changes the choice. One made by the mouse has buttons below it,
// which take a row. The cursor is on a line for as long as lines are chosen.
func (p *Pane) setChoice(c choice) {
	if c.how != ByCursor {
		c.diff = p.content.Diff
		if p.on != "" {
			p.on, p.within = "", 0
		}
	}
	if c.how != ByMouse && p.choice.how != ByMouse {
		p.choice = c
		return
	}
	p.keepPlace(func() {
		p.choice = c
		p.place()
	})
}
