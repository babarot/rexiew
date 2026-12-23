package prpane

import (
	"image/color"
	"strings"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// fold is a part of the list that can be folded.
type fold uint8

const (
	noFold fold = iota
	checks
	passed // the checks that need no look, within checks
	comments
	resolved // the threads that are done with, within comments
)

// row is a row of the list: an item, the heading of a part, or a note on what is
// not in the list.
type row struct {
	item int // in Ready.items, or -1
	head fold
	in   fold // the innermost part it is in
	note text.Line
}

// same reports whether two rows are the same one, before and after a reading.
func (a row) same(b row, was, now *Ready) bool {
	if a.item >= 0 && b.item >= 0 {
		return was.items[a.item].ID == now.items[b.item].ID
	}
	return a.item < 0 && b.item < 0 && a.head == b.head && a.in == b.in && (a.head != noFold || a.note == b.note)
}

type list struct {
	width, height int
	flat          bool // the form of the popup of a narrow screen
	focused       bool

	rows   []row
	folded map[fold]bool
	last   *Ready // the pull request shown last, also while there is none
	cursor int
	top    int
	// free is set while the wheel or the scrollbar has moved the rows, so that
	// nothing brings the cursor back in sight until a key does.
	free bool
	// waiting is the item pressed once in the flat form.
	waiting string
}

// SetListSize gives the list its size, inside of its frame, with the scrollbar.
// Flat is the form for the popup of a narrow screen.
func (p *Pane) SetListSize(width, height int, flat bool) {
	l := &p.list
	l.width, l.height = max(width, 0), max(height, 0)
	if flat != l.flat {
		l.flat, l.waiting = flat, ""
	}
	p.followCursor()
}

// SetListFocused tells whether the keys go to the list. As for the list of files
// it is to be told after a press, so that the rows do not move under the mouse.
func (p *Pane) SetListFocused(focused bool) {
	if focused != p.list.focused {
		p.list.focused = focused
		p.followCursor()
	}
}

// Rows is how many rows the list has, for the height of the popup.
func (p *Pane) Rows() int { return len(p.list.rows) }

// layoutList makes the rows, with those that are folded left out.
func (p *Pane) layoutList() {
	l, r := &p.list, p.ready
	l.rows = nil
	if r == nil {
		return
	}
	add := func(rows ...row) { l.rows = append(l.rows, rows...) }
	note := func(in fold, t text.Line) { add(row{item: -1, in: in, note: t}) }
	items := func(in fold, want func(Item) bool) (n int) {
		for i := range r.items {
			if want(r.items[i]) {
				add(row{item: i, in: in})
				n++
			}
		}
		return n
	}
	add(row{item: 0})

	add(row{item: -1, head: checks, in: checks})
	if !l.folded[checks] {
		listed := items(checks, func(i Item) bool { return i.Kind == Check && !done(i.Check.Result) })
		t := r.PR.Tally
		if n := t.Failed + t.Pending - listed; n > 0 {
			note(checks, text.Concat(text.Const("… "), text.Int(n), text.Const(" more")))
		}
		if t.Unread > 0 {
			note(checks, text.Concat(text.Const("… "), text.Int(t.Unread), text.Const(" not read")))
		}
		if t.Passed+t.Skipped > 0 {
			add(row{item: -1, head: passed, in: passed})
			if !l.folded[passed] {
				listed = items(passed, func(i Item) bool { return i.Kind == Check && done(i.Check.Result) })
				if n := t.Passed + t.Skipped - listed; n > 0 {
					note(passed, text.Concat(text.Const("… "), text.Int(n), text.Const(" more")))
				}
			}
		}
	}

	add(row{item: -1, head: comments, in: comments})
	if l.folded[comments] {
		return
	}
	items(comments, func(i Item) bool { return i.said() && (i.Kind != Thread || !i.Thread.Resolved) })
	done := 0
	for _, i := range r.items {
		if i.Kind == Thread && i.Thread.Resolved {
			done++
		}
	}
	if done > 0 {
		add(row{item: -1, head: resolved, in: resolved})
		if !l.folded[resolved] {
			items(resolved, func(i Item) bool { return i.Kind == Thread && i.Thread.Resolved })
		}
	}
	if m := r.PR.More; m.Threads+m.Comments+m.Reviews > 0 {
		note(comments, text.Concat(text.Const("… up to "), text.Int(m.Threads+m.Comments+m.Reviews), text.Const(" more")))
	}
	for _, part := range r.PR.Unread {
		if part != forge.PartChecks {
			note(comments, text.Concat(partName(part), text.Const(" not read")))
		}
	}
}

func partName(p forge.Part) text.Line { return text.Clean(string(p)).Line() }

// rowPlace is a row of the list, to be found again in another one.
type rowPlace struct {
	row
	n     int
	of    *Ready
	below int // how far below the top of the list it is
}

// rowAt is the row of the cursor.
func (p *Pane) rowAt() (at rowPlace) {
	l := &p.list
	at.n, at.of, at.below = l.cursor, l.last, l.cursor-l.top
	if l.cursor < len(l.rows) {
		at.row = l.rows[l.cursor]
	} else {
		at.row = row{item: -1}
	}
	return at
}

// toRow puts the cursor on a row of the list from before, as high on the screen
// as it was.
func (p *Pane) toRow(at rowPlace) {
	l := &p.list
	l.waiting = ""
	found := -1
	for i, r := range l.rows {
		if at.of != nil && at.same(r, at.of, p.ready) {
			found = i
			break
		}
	}
	switch {
	case found >= 0:
		l.cursor = found
	case at.item >= 0:
		l.cursor = p.rowOf(p.chosen)
	default:
		l.cursor = min(at.n, len(l.rows)-1)
	}
	l.top = l.cursor - at.below
	p.followCursor()
}

// rowOf is the row of an item, or that of what it is folded in.
func (p *Pane) rowOf(item int) int {
	i := p.ready.items[item]
	var in []fold
	switch {
	case i.Kind == Check && done(i.Check.Result):
		in = []fold{passed, checks}
	case i.Kind == Check:
		in = []fold{checks}
	case i.Kind == Thread && i.Thread.Resolved:
		in = []fold{resolved, comments}
	case i.said():
		in = []fold{comments}
	}
	for n, r := range p.list.rows {
		if r.item == item {
			return n
		}
	}
	for _, f := range in {
		for n, r := range p.list.rows {
			if r.head == f {
				return n
			}
		}
	}
	return 0
}

// marked is the row that stands out: that of the cursor, or without the focus
// that of the item whose text is shown.
func (p *Pane) marked() int {
	if p.list.focused || p.list.flat || p.ready == nil {
		return p.list.cursor
	}
	return p.rowOf(p.chosen)
}

func (p *Pane) scrollListTo(top int) {
	l := &p.list
	l.top = min(max(top, 0), max(len(l.rows)-max(l.height, 1), 0))
}

func (p *Pane) followCursor() {
	l := &p.list
	p.scrollListTo(l.top)
	if l.free || l.height == 0 {
		return
	}
	at := p.marked()
	if at < l.top {
		p.scrollListTo(at)
	} else if at >= l.top+l.height {
		p.scrollListTo(at - l.height + 1)
	}
}

// ToChosen puts the cursor on the chosen item, for opening the popup.
func (p *Pane) ToChosen() {
	p.list.free, p.list.waiting = false, ""
	if p.ready != nil {
		p.list.cursor = p.rowOf(p.chosen)
	}
	p.followCursor()
}

// StopWaiting forgets the first of two presses, when the second did not come
// in time.
func (p *Pane) StopWaiting() { p.list.waiting = "" }

// List is the list for the keys that move the cursor.
type List struct{ p *Pane }

// List is the list, and Body the text, each to be moved in.
func (p *Pane) List() List { return List{p} }

// Down moves the cursor n rows down, or up when n is below 0. An item it comes
// to is chosen, but in the popup, where it is to be entered first.
func (l List) Down(n int) {
	s := &l.p.list
	if len(s.rows) == 0 {
		return
	}
	s.cursor = min(max(s.cursor+n, 0), len(s.rows)-1)
	l.p.moved()
}

// Page moves the cursor n times the height of the list down.
func (l List) Page(n int) { l.Down(n * max(l.p.list.height, 1)) }

// HalfPage moves the cursor by half of what Page does.
func (l List) HalfPage(n int) { l.Down(n * max((l.p.list.height+1)/2, 1)) }

func (p *Pane) moved() {
	l := &p.list
	l.free, l.waiting = false, ""
	if r := l.rows[l.cursor]; r.item >= 0 && !l.flat {
		p.choose(r.item)
	}
	p.followCursor()
}

// Step chooses the item after the one that is chosen, or before it when d is
// below 0, and reports whether there is one. Those that are folded are passed
// over. With said it is one that somebody said something in.
func (p *Pane) Step(d int, said bool) bool {
	if p.ready == nil {
		return false
	}
	l := &p.list
	at := p.rowOf(p.chosen)
	for at += d; at >= 0 && at < len(l.rows); at += d {
		if r := l.rows[at]; r.item >= 0 && (!said || p.ready.items[r.item].said()) {
			l.cursor = at
			p.choose(r.item)
			p.moved()
			return true
		}
	}
	return false
}

// OnFold reports whether the cursor is on something to fold or unfold.
func (p *Pane) OnFold() bool {
	return p.list.cursor < len(p.list.rows) && p.list.rows[p.list.cursor].head != noFold
}

// Fold folds the part of the list the cursor is on or in, with the cursor on its
// heading, and reports whether it did.
func (p *Pane) Fold() bool { return p.setFold(true) }

// Unfold unfolds the part the cursor is on, and reports whether it did.
func (p *Pane) Unfold() bool { return p.setFold(false) }

func (p *Pane) setFold(folded bool) bool {
	l := &p.list
	l.waiting = ""
	if l.cursor >= len(l.rows) {
		return false
	}
	f := l.rows[l.cursor].head
	if folded {
		f = l.rows[l.cursor].in
		if l.folded[f] { // a part that is folded within another
			f = map[fold]fold{passed: checks, resolved: comments}[f]
		}
	}
	if f == noFold || l.folded[f] == folded {
		return false
	}
	p.toggle(f)
	p.moved()
	return true
}

func (p *Pane) toggle(f fold) {
	l := &p.list
	l.folded[f] = !l.folded[f]
	p.layoutList()
	for i, r := range l.rows {
		if r.head == f {
			l.cursor = i
		}
	}
}

// Enter does what enter is for where the cursor is: a part is folded or unfolded,
// and an item is chosen, which it was before but for the popup.
func (p *Pane) Enter() Did {
	l := &p.list
	if l.cursor >= len(l.rows) {
		return Nothing
	}
	l.free, l.waiting = false, ""
	r := l.rows[l.cursor]
	switch {
	case r.head != noFold:
		p.toggle(r.head)
		p.followCursor()
		return Toggled
	case r.item >= 0:
		p.choose(r.item)
		return Showed
	}
	return Nothing
}

// ScrollList moves the rows of the list n down, and nothing else.
func (p *Pane) ScrollList(n int) {
	p.list.free = true
	p.scrollListTo(p.list.top + n)
}

// What the places of the list are. An item is known by its ID, so that a press
// does not reach another when the list changed after it was drawn.
type (
	itemTarget struct{ id string }
	foldTarget struct{ f fold }
)

// PressList does what a press at a place of the last ListView asks for.
func (p *Pane) PressList(h draw.Hit) Did {
	l := &p.list
	first := l.waiting
	l.waiting = ""
	switch t := h.Target.(type) {
	case barTarget:
		l.free = true
		p.scrollListTo(draw.Bar{Top: l.top, Room: l.height, Total: len(l.rows)}.Press(h.Y))
		return Scrolled
	case foldTarget:
		for i, r := range l.rows {
			if r.head == t.f {
				l.cursor, l.free = i, false
				p.toggle(t.f)
				p.scrollListTo(l.top)
				return Toggled
			}
		}
	case itemTarget:
		for i, r := range l.rows {
			if r.item < 0 || p.ready.items[r.item].ID != t.id {
				continue
			}
			l.cursor, l.free = i, false
			if l.flat && first != t.id {
				l.waiting = t.id
				return Waits
			}
			if r.item == p.chosen {
				return Again
			}
			p.choose(r.item)
			return Showed
		}
	}
	return Nothing
}

// ListView draws the list.
func (p *Pane) ListView() View {
	l := &p.list
	v := View{Lines: make([]draw.Line, l.height)}
	if l.width == 0 || l.height == 0 {
		return v
	}
	ground := p.theme.Plain.Ground
	room := l.width - 1
	bar := draw.Bar{Top: l.top, Room: l.height, Total: len(l.rows)}
	for y := range l.height {
		var line draw.Line
		if n := l.top + y; n < len(l.rows) {
			var target any
			line, target = p.drawRow(n, room)
			if target != nil && room > 0 {
				v.Places = append(v.Places, draw.Place{Y: y, W: room, H: 1, Target: target})
			}
		}
		v.Lines[y] = draw.Join(p.pen.Fit(line, room, ground), bar.Cell(y, p.theme))
	}
	if bar.Shown() {
		v.Places = append(v.Places, draw.Place{X: room, W: 1, H: l.height, Target: barTarget{}})
	}
	return v
}

// drawRow is a row of the list, w cells wide, and what a press on it is on.
func (p *Pane) drawRow(n, w int) (draw.Line, any) {
	r, on := p.list.rows[n], p.theme.Plain
	if n == p.marked() && (p.ready != nil) {
		on = p.theme.Selected
	}
	c := cells{mark: text.Const(" ")}
	if p.list.flat && n == p.list.cursor {
		c.mark = text.Const("▎")
	}
	run := func(t text.Line, ink color.Color) draw.Run { return draw.Run{Text: t, Style: draw.Style{Ink: ink}} }
	sign := func(f fold) text.Line {
		if p.list.folded[f] {
			return text.Const("▸ ")
		}
		return text.Const("▾ ")
	}
	var target any
	pr := p.ready.PR
	switch {
	case r.head == checks:
		target = foldTarget{checks}
		c.lead = run(sign(checks), on.Faint)
		c.name = run(text.Concat(text.Const("checks ("), text.Int(pr.Tally.Total()), text.Const(")")), on.Text)
		c.name.Bold = true
		c.tail = p.tally(pr, on)
	case r.head == comments:
		target = foldTarget{comments}
		c.lead = run(sign(comments), on.Faint)
		c.name = run(text.Concat(text.Const("comments ("), text.Int(p.saidCount()), text.Const(")")), on.Text)
		c.name.Bold = true
	case r.head == passed:
		target = foldTarget{passed}
		c.lead = run(text.Concat(text.Const("  "), sign(passed)), on.Faint)
		var words text.Line
		if t := pr.Tally; t.Passed > 0 {
			words = text.Concat(text.Int(t.Passed), text.Const(" passed"))
		}
		if t := pr.Tally; t.Skipped > 0 {
			if words != (text.Line{}) {
				words = text.Concat(words, text.Const(", "))
			}
			words = text.Concat(words, text.Int(t.Skipped), text.Const(" skipped"))
		}
		c.name = run(words, on.Faint)
	case r.head == resolved:
		target = foldTarget{resolved}
		done := 0
		for _, t := range pr.Threads {
			if t.Resolved {
				done++
			}
		}
		c.lead = run(text.Concat(text.Const("  "), sign(resolved)), on.Faint)
		c.name = run(text.Concat(text.Int(done), text.Const(" resolved")), on.Faint)
	case r.item < 0:
		c.lead = run(text.Const("  "), nil)
		c.name = run(r.note, on.Faint)
		c.name.Italic = true
	default:
		i := p.ready.items[r.item]
		target = itemTarget{i.ID}
		p.itemCells(&c, i, on)
		c.name.Bold = r.item == p.chosen
		if r.in == passed || r.in == resolved {
			c.lead.Text = text.Concat(text.Const("  "), c.lead.Text)
		}
		if p.list.waiting == i.ID {
			c.note = run(text.Const(" tap again to open"), on.Comment)
		}
	}
	return p.assemble(c, w, on), target
}

func (p *Pane) saidCount() int {
	n := 0
	for _, i := range p.ready.items {
		if i.said() {
			n++
		}
	}
	return n
}

// tally is what of the checks needs a look.
func (p *Pane) tally(pr *forge.PR, on theme.Surface) []draw.Run {
	var out []draw.Run
	add := func(mark text.Line, n int, ink color.Color) {
		if len(out) > 0 {
			mark = text.Concat(text.Const(" "), mark)
		}
		if n > 0 {
			mark = text.Concat(mark, text.Int(n))
		}
		out = append(out, draw.Run{Text: mark, Style: draw.Style{Ink: ink, Bold: true}})
	}
	t := pr.Tally
	if t.Failed > 0 {
		add(text.Const("✗"), t.Failed, on.Deleted)
	}
	if t.Pending > 0 {
		add(text.Const("◌"), t.Pending, on.Modified)
	}
	unread := t.Unread > 0
	for _, part := range pr.Unread {
		unread = unread || part == forge.PartChecks
	}
	switch {
	case unread && t.Total() == t.Unread:
		add(text.Const("not read"), 0, on.Faint)
	case unread:
		add(text.Const("?"), t.Unread, on.Faint)
	case len(out) == 0 && t.Total() > 0:
		add(text.Const("✓"), 0, on.Added)
	}
	return out
}

func (p *Pane) itemCells(c *cells, i Item, on theme.Surface) {
	run := func(t text.Line, ink color.Color) draw.Run { return draw.Run{Text: t, Style: draw.Style{Ink: ink}} }
	c.lead, c.name = run(text.Const("  "), nil), draw.Run{Style: draw.Style{Ink: on.Text}}
	when := func() {
		if !i.created().IsZero() {
			c.tail = append(c.tail, run(draw.Age(i.created(), p.now), on.Faint))
		}
	}
	word := func(t text.Line, ink color.Color) { c.tail = append(c.tail, run(text.Concat(t, text.Const(" ")), ink)) }
	switch i.Kind {
	case Description:
		c.lead, c.name.Text = draw.Run{}, text.Const("description")
	case Check:
		mark, ink := resultMark(i.Check.Result, on)
		c.lead = run(text.Concat(text.Const("  "), mark, text.Const(" ")), ink)
		c.name.Text = i.Check.Name
		if took, ok := i.Check.Took(p.now); ok {
			c.tail = append(c.tail, run(seconds(took), on.Faint))
		}
	case Thread:
		c.name.Text, c.keepEnd = where(i.Thread, true), true
		c.note = run(text.Concat(text.Const(" "), i.Thread.Comments[0].Author), on.Faint)
		switch {
		case i.Thread.Outdated:
			word(text.Const("outdated"), on.Modified)
		case i.Thread.Removed:
			word(text.Const("removed"), on.Deleted)
		}
		if p.quoted[i.ID] {
			word(text.Const("●"), on.Comment)
		}
		when()
	case Comment:
		c.name.Text = i.Comment.Author
		if i.Comment.Hidden {
			word(text.Const("hidden"), on.Faint)
		}
		when()
	case Review:
		c.name.Text = i.Review.Author
		switch i.Review.Says {
		case forge.Approved:
			word(text.Const("approved"), on.Added)
		case forge.ChangesRequested:
			word(text.Const("changes"), on.Deleted)
		}
		when()
	}
}

func resultMark(r forge.Result, on theme.Surface) (text.Line, color.Color) {
	switch r {
	case forge.Failed:
		return text.Const("✗"), on.Deleted
	case forge.Passed:
		return text.Const("✓"), on.Added
	case forge.Skipped:
		return text.Const("-"), on.Faint
	}
	return text.Const("◌"), on.Modified
}

// where is what a thread is on, as in cart.go:31 or with its folders.
func where(t *forge.Thread, short bool) text.Line {
	if t.Path == (forge.Path{}) {
		return text.Const("a file")
	}
	path := t.Path.Slash()
	if short {
		path = path[strings.LastIndexByte(path, '/')+1:]
	}
	out := text.Name(path)
	if t.Line <= 0 {
		return out
	}
	out = text.Concat(out, text.Const(":"))
	if t.Start > 0 && t.Start < t.Line {
		out = text.Concat(out, text.Int(t.Start), text.Const("-"))
	}
	return text.Concat(out, text.Int(t.Line))
}

// cells are the parts of a row: a mark, what it starts with, the name, a note
// right after it, and what stands at the right.
type cells struct {
	mark             text.Line
	lead, name, note draw.Run
	tail             []draw.Run
	keepEnd          bool // a name that is too long loses its start
}

// assemble puts the parts in a row of w cells. The note gives way first, and then
// the name, down to a few cells.
func (p *Pane) assemble(c cells, w int, on theme.Surface) draw.Line {
	line := func(runs ...draw.Run) draw.Line {
		for i := range runs {
			runs[i].Ground = on.Ground
		}
		return p.pen.Line(runs...)
	}
	lead := line(draw.Run{Text: c.mark, Style: draw.Style{Ink: on.Frame, Bold: true}}, c.lead)
	tail := line(c.tail...)
	const least = 4                                                // of a name
	for len(c.tail) > 1 && lead.Width()+least+2+tail.Width() > w { // the last part tells the most
		c.tail = c.tail[1:]
		tail = line(c.tail...)
	}
	room := w - lead.Width() - tail.Width()
	if tail.Width() > 0 {
		room -= 2
	}
	wide := p.pen.Width(c.name.Text)
	nameRoom := max(min(wide, room), min(wide, least))
	name := line(c.name)
	switch {
	case wide <= nameRoom:
	case c.keepEnd:
		part := p.pen.Part(c.name.Text, wide-nameRoom+1, wide)
		c.name.Text = text.Concat(text.Const("…"), c.name.Text.Slice(part.Start, part.End))
		name = line(c.name)
	default:
		name = p.pen.Fit(name, nameRoom, on.Ground)
	}
	left := draw.Join(lead, name)
	if rest := room - name.Width(); rest > 2 {
		note := line(c.note)
		left = draw.Join(left, p.pen.Fit(note, min(note.Width(), rest), on.Ground))
	}
	gap := w - left.Width() - tail.Width() - 1
	if tail.Width() == 0 || gap < 1 {
		return p.pen.Fit(left, w, on.Ground)
	}
	return draw.Join(left, draw.Blank(gap, on.Ground), tail, draw.Blank(1, on.Ground))
}
