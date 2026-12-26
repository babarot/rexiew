package diffpane

// Around is what a pane is told that is drawn as one of several, one below
// another, that scroll as one. Its rows are drawn with Part then, and not with
// View. It scrolls as before, over what is above and below it too. The zero value
// is for a pane alone.
type Around struct {
	// Above and Below are how many rows there are to scroll to before the first
	// row of the file and after its last.
	Above, Below int
	// Covered is how many rows at the top of the height something else is drawn
	// over. What the pane brings in sight, it brings below them. There are to be
	// as many Above at least, or the first rows of the file cannot be reached.
	Covered int
	// Idle tells that the cursor is in another pane, or on none.
	Idle bool
}

// SetAround tells the pane what is around it. It costs nothing when only the rows
// above and below change, and nothing on the screen moves by it.
func (p *Pane) SetAround(a Around) {
	if a.Covered == p.around.Covered {
		p.around = a
		return
	}
	p.keepPlace(func() {
		p.around = a
		if p.writing() != nil {
			p.sizeField()
			p.place()
		}
	})
}

// lowest and highest are how far one can scroll.
func (p *Pane) lowest() int  { return -p.around.Above }
func (p *Pane) highest() int { return max(p.total()+p.around.Below-p.height, p.lowest()) }

// seen is the first row of the file that is not covered, and sight how many rows
// there are from it on.
func (p *Pane) seen() int  { return p.top + p.around.Covered }
func (p *Pane) sight() int { return max(p.height-p.around.Covered, 0) }

// Rows is how many rows the file takes, or the note in its place.
func (p *Pane) Rows() int {
	if !p.hasLines() {
		return len(p.noteRows())
	}
	return p.total()
}

// Top is the row of the file at the top of the height, which is below 0 where the
// file begins further down.
func (p *Pane) Top() int { return p.top }

// SetTop scrolls to have a row there.
func (p *Pane) SetTop(row int) { p.top = row }

// CursorRow is the row of the file the cursor is in, and that of the cursor in the
// text while a comment is written. It is false when there are no lines.
func (p *Pane) CursorRow() (int, bool) {
	switch {
	case !p.hasLines():
		return 0, false
	case p.draftBox() != nil:
		return p.textRow(p.draftBox()), true
	}
	return p.tops[p.at()] + p.within, true
}

// Follow scrolls as little as it takes to have the cursor in sight.
func (p *Pane) Follow() { p.follow(p.settings.ScrollOff) }

// Enter puts the cursor in a row, or where it cannot be there, in the next one it
// can be in the direction of by. Nothing is scrolled.
func (p *Pane) Enter(row, by int) {
	if !p.ready() {
		return
	}
	row = min(max(row, 0), p.total()-1)
	i := p.itemAt(row)
	if tall := p.heightOf(i) > p.sight(); by > 0 && p.tops[i] < row && !tall && i+1 < len(p.items) {
		i++ // the first row of this one is above
	}
	i = p.stopNear(i, by)
	p.step(i)
	if p.heightOf(i) > p.sight() {
		p.within = min(max(row-p.tops[i], 0), p.heightOf(i)-1)
	}
	p.moveIn()
}
