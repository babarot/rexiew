package prpane

import (
	"image/color"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
)

// On a narrow screen there is no room for the list beside the text, and going
// from one text to the next is a lot of taps. So there the text is that of the
// whole pull request, one item below the other, with what is folded in the list
// folded here too. The chosen item is then the one that keys are for: it goes
// along when the text is scrolled away from it.

const (
	// longest is how many rows of a message are shown in the whole before it is
	// cut, and kept how many are left of it then.
	longest = 7
	kept    = 5
)

// wholePlace is the key in body.left of where one is in the whole.
const wholePlace = ""

// span is where an item is in the lines of the whole.
type span struct {
	item     int
	from, to int
	// folds tells that something in it can be folded, shut that something is, and
	// opened that something was unfolded.
	folds, shut, opened bool
	long                []string // the keys in body.long of its long messages
}

// The targets in the whole. An item is known by its ID, as in the list.
type (
	// madeTarget is what a row does, and which row that was.
	madeTarget struct {
		n  int
		of any
	}
	actTarget struct {
		id  string
		did Did
	}
	longTarget    struct{ key string }
	sectionTarget struct{ f fold }
)

// whole makes the lines of all items.
func (p *Pane) whole() ([]line, []span) {
	r := p.ready
	w := &writer{p: p, on: p.theme.Plain, all: true, item: -1}
	room := max(p.body.width-1, 0) // less the scrollbar
	plain := func() { w.box, w.indent, w.width = false, 1, max(room-2, 1) }

	plain()
	w.begin(0)
	w.sec = about
	w.head(r.PR)
	w.item = -1
	w.gap("described")
	if w.band(room, described, text.Const("Description"), nil) {
		w.item, w.in = 0, r.items[0].ID
		w.descr(r.PR.Body)
	}
	w.end()

	first := false // the row after a heading
	for _, row := range p.list.rows {
		plain()
		w.item, w.in = -1, ""
		switch {
		case row.item == 0:
			continue
		case row.head == checks || row.head == comments:
			name, n, tail := text.Const("Checks ("), r.PR.Tally.Total(), p.tally(r.PR, p.theme.Bar)
			w.sec = row.head
			if row.head == comments {
				name, n, tail = text.Const("Comments ("), p.saidCount(), nil
				w.gap("comments")
			} else {
				w.gap("checks")
			}
			w.band(room, row.head, text.Concat(name, text.Int(n), text.Const(")")), tail)
			first = true
			continue
		case row.item > 0 && r.items[row.item].Kind == Check:
			w.begin(row.item)
			w.checkRow(r.items[row.item], room)
			w.end()
		case row.item > 0:
			if !first {
				w.gap(r.items[row.item].ID)
			}
			w.begin(row.item)
			w.boxed(r.items[row.item], room)
			w.end()
		case row.head != noFold:
			if w.sec == comments && !first {
				w.gap("resolved")
			}
			w.part = "done"
			w.put(p.pen.Fit(p.pen.Line(w.run(text.Concat(p.sign(row.head), p.doneWords(row.head)), w.on.Faint)), w.width, w.on.Ground), foldTarget{row.head})
		default:
			w.part = "note " + row.note.String()
			w.say(row.note, draw.Style{Ink: w.on.Faint, Italic: true})
		}
		first = false
	}
	if n := p.saidCount(); n == 0 && first && !p.list.folded[comments] {
		w.part = "none"
		w.say(text.Const("no comments yet"), draw.Style{Ink: w.on.Faint})
	}
	return w.lines, w.spans
}

// begin starts the lines of an item, and end ends them.
func (w *writer) begin(item int) {
	id := w.p.ready.items[item].ID
	w.item, w.in, w.open = item, id, w.p.body.open[id]
	w.spans = append(w.spans, span{item: item, from: len(w.lines)})
}

func (w *writer) end() {
	w.spans[len(w.spans)-1].to = len(w.lines)
	w.item, w.in = -1, ""
}

// gap is a blank row above something. It has its name, to be told from the others.
func (w *writer) gap(above string) {
	in := w.in
	w.in, w.part = "", "above "+above
	w.blank()
	w.in = in
}

// wide adds a row that is as wide as the pane, with how it looks when its item is
// the chosen one.
func (w *writer) wide(l, lit draw.Line, acts draw.Places, target any) {
	w.lines = append(w.lines, line{Line: l, lit: lit, anchor: w.next(), copied: copied{none: true}, item: w.item, sec: w.sec, acts: acts, target: target})
}

// band is the heading of a section, and reports whether that is unfolded.
func (w *writer) band(room int, f fold, name text.Line, tail []draw.Run) bool {
	in := w.p.theme.Bar
	c := cells{mark: text.Const(" "), tail: tail}
	c.lead = draw.Run{Text: w.p.sign(f), Style: draw.Style{Ink: in.Faint}}
	c.name = draw.Run{Text: name, Style: draw.Style{Ink: in.Heading, Bold: true}}
	w.in, w.part = "", "heading "+name.String()
	w.wide(w.p.pen.Fit(w.p.assemble(c, room, in), room, in.Ground), draw.Line{}, nil, foldTarget{f})
	return !w.p.list.folded[f]
}

// checkRow is a check in one row, and what it says of itself.
func (w *writer) checkRow(i Item, room int) {
	mark, ink := resultMark(i.Check.Result, w.on)
	c := cells{mark: text.Const(" ")}
	c.lead = w.run(text.Concat(mark, text.Const(" ")), ink)
	c.name = w.run(i.Check.Name, w.on.Text)
	if i.Check.Workflow != (text.Line{}) {
		c.note = w.run(text.Concat(text.Const(" in "), i.Check.Workflow), w.on.Faint)
	}
	if took, ok := i.Check.Took(w.p.now); ok {
		c.tail = []draw.Run{w.run(seconds(took), w.on.Faint)}
	}
	var target any
	if i.URL() != (forge.Link{}) {
		target = actTarget{i.ID, Browses}
	}
	quiet := w.p.assemble(c, room, w.on)
	c.mark = text.Const("▎")
	w.part = "check"
	w.wide(quiet, w.p.assemble(c, room, w.on), nil, target)
	if i.Check.Summary.Text != (text.Prose{}) {
		w.indent, w.width = 3, max(room-4, 1)
		w.part = "summary"
		w.message(i.Check.Summary)
	}
}

// both is a row in the two looks a box has: that of the chosen one, and the other.
func (w *writer) both(row func(edge draw.Style) draw.Line) (l, lit draw.Line) {
	in := func(ink color.Color) draw.Line { return row(draw.Style{Ink: ink, Ground: w.on.Ground}) }
	return in(w.on.Faint), in(w.on.Frame)
}

// boxed is what somebody said, in a box. In there the texts have no bar and are
// set in, so that a name within one cannot pass for the name of who says it, which
// begins at the edge.
func (w *writer) boxed(i Item, room int) {
	pen := w.p.pen
	w.part = "top"
	w.boxTop(i, room)
	w.box, w.indent, w.width = true, 2, max(room-4, 1)
	switch i.Kind {
	case Thread:
		w.part = "head"
		if i.Thread.Path == (forge.Path{}) {
			w.say(standing(i.Thread), draw.Style{Ink: w.on.Modified})
		}
		for _, c := range i.Thread.Code {
			w.code(c)
		}
		w.said(i.Thread, func(first bool) {
			switch {
			case !first:
				w.edged(func(edge draw.Style) draw.Line {
					rule := draw.Run{Text: text.Const("─").Repeat(max(room-2, 0)), Style: draw.Style{Ink: w.p.theme.Border, Ground: w.on.Ground}}
					return pen.Fit(pen.Line(draw.Run{Text: text.Const("├"), Style: edge}, rule, draw.Run{Text: text.Const("┤"), Style: edge}), room, w.on.Ground)
				})
			case len(i.Thread.Code) > 0:
				w.blank()
			}
		})
	case Comment:
		w.part = "comment"
		w.words(text.Line{}, i.Comment.Body, i.Comment.Hidden)
	case Review:
		w.part = "review"
		w.words(said(i.Review.Says), i.Review.Body, false)
	}
	w.part = "bottom"
	w.boxBottom(i, room)
}

// edged is wide for a row with an edge at both ends.
func (w *writer) edged(row func(edge draw.Style) draw.Line) {
	l, lit := w.both(row)
	w.wide(l, lit, nil, nil)
}

// boxTop is the top edge: what a thread is on, or who said it, and how it stands.
func (w *writer) boxTop(i Item, room int) {
	pen, in := w.p.pen, w.on
	var c cells
	w.p.itemCells(&c, i, in)
	c.name.Ink, c.name.Bold = in.Heading, true
	if i.Kind == Thread {
		c.name.Ink, c.name.Text = in.Name, where(i.Thread, false)
	}
	if i.Kind == Review && i.Review.Says == forge.ChangesRequested {
		c.tail[0].Text = text.Const("changes requested ")
	}
	grounded := func(runs ...draw.Run) draw.Line {
		for n := range runs {
			runs[n].Ground = in.Ground
		}
		return pen.Line(runs...)
	}
	const around, least = 6, 4 // the corners with a blank each, and one beside each part
	tail := grounded(c.tail...)
	for len(c.tail) > 0 && around+least+tail.Width() > room {
		c.tail = c.tail[1:]
		tail = grounded(c.tail...)
	}
	left := max(room-around-tail.Width(), 0)
	if c.keepEnd {
		c.name.Text = pen.CutStart(c.name.Text, left)
	}
	name := grounded(c.name)
	name = pen.Fit(name, min(name.Width(), left), in.Ground)
	w.edged(func(edge draw.Style) draw.Line {
		line := func(t text.Line) draw.Line { return pen.Line(draw.Run{Text: t, Style: edge}) }
		start, end := draw.Join(line(text.Const("╭ ")), name, line(text.Const(" "))), line(text.Const("╮"))
		if tail.Width() > 0 {
			end = draw.Join(line(text.Const(" ")), tail, line(text.Const(" ╮")))
		}
		fill := text.Const("─").Repeat(max(room-start.Width()-end.Width(), 0))
		return pen.Fit(draw.Join(start, line(fill), end), room, in.Ground)
	})
}

// boxBottom is the bottom edge, with what can be done with the item.
func (w *writer) boxBottom(i Item, room int) {
	pen, in := w.p.pen, w.on
	var labels []draw.Label
	add := func(name text.Line, did Did) {
		l := draw.Label{Run: w.run(name, in.Heading), Target: actTarget{i.ID, did}}
		l.Bold = true
		if len(labels) > 0 {
			labels = append(labels, draw.Label{Run: w.run(text.Const(" · "), in.Faint)})
		}
		labels = append(labels, l)
	}
	if i.Kind == Thread {
		if i.Thread.OnLine() {
			add(text.Const("jump"), Jumps)
			if w.p.quoted[i.ID] {
				add(text.Const("edit quote"), Quotes)
			} else {
				add(text.Const("quote"), Quotes)
			}
		} else {
			add(text.Const("open file"), Jumps)
		}
	}
	if i.URL() != (forge.Link{}) {
		add(text.Const("browser"), Browses)
	}
	const before, after = 3, 2 // "╰─ ", and " ╯"
	buttons, places := pen.Labels(labels...)
	for len(labels) > 0 && before+buttons.Width()+after > room {
		labels = labels[:max(len(labels)-2, 0)]
		buttons, places = pen.Labels(labels...)
	}
	l, lit := w.both(func(edge draw.Style) draw.Line {
		line := func(t text.Line) draw.Line { return pen.Line(draw.Run{Text: t, Style: edge}) }
		start := line(text.Const("╰"))
		if buttons.Width() > 0 {
			start = draw.Join(line(text.Const("╰─ ")), buttons, line(text.Const(" ")))
		}
		fill := text.Const("─").Repeat(max(room-start.Width()-1, 0))
		return pen.Fit(draw.Join(start, line(fill), line(text.Const("╯"))), room, in.Ground)
	})
	w.wide(l, lit, places.Move(before, 0), nil)
}

// shorten cuts a message, which is all rows but the first from, when it is long
// and nobody asked for the rest.
func (w *writer) shorten(from int) {
	if !w.all || w.item < 0 || len(w.lines)-from <= longest {
		return
	}
	s, key := &w.spans[len(w.spans)-1], w.next().part
	s.folds, s.long = true, append(s.long, key)
	words := text.Const("show less")
	if w.p.body.long[key] {
		s.opened = true
	} else {
		s.shut = true
		words = text.Concat(text.Const("… "), text.Int(len(w.lines)-from-kept), text.Const(" more lines"))
		w.lines = w.lines[:from+kept]
	}
	w.put(w.p.pen.Fit(w.p.pen.Line(w.run(words, w.on.Heading)), w.width, w.on.Ground), longTarget{key})
}

// spanOf is where an item is in the whole, or nil when it is folded away.
func (b *body) spanOf(item int) *span {
	for n := range b.spans {
		if b.spans[n].item == item {
			return &b.spans[n]
		}
	}
	return nil
}

// followSight chooses an item that is in sight when the chosen one no longer is.
// It stays while its first row is, or while it is what stands in the middle.
func (p *Pane) followSight() {
	b := &p.body
	from, to := b.top, b.top+max(b.height, 1)
	if s := b.spanOf(p.chosen); s != nil {
		if middle := (from + to) / 2; s.from >= from && s.from < to || s.from <= middle && s.to > middle {
			return
		}
	}
	at := 0
	for _, s := range b.spans {
		if s.from <= from {
			at = s.item // what the first row is of, unless another begins in sight
		}
		if s.from >= from && s.from < to {
			at = s.item
			break
		}
	}
	p.chosen = at
}

// scrolled is after the hand moved the text.
func (p *Pane) scrolled() {
	if p.body.narrow && p.ready != nil {
		p.body.goal = noFold
		p.followSight()
	}
}

// toItem chooses an item and scrolls the whole to it.
func (p *Pane) toItem(item int) {
	b := p.laid()
	p.chosen = item
	if s := b.spanOf(item); s != nil {
		b.scrollTo(s.from)
		b.goal = b.lines[s.from].sec
	}
}

// toSection scrolls the whole to a section, and chooses its first item.
func (p *Pane) toSection(f fold) {
	if p.list.folded[f] {
		p.toggle(f)
	}
	b := p.laid()
	for n, l := range b.lines {
		if l.sec != f {
			continue
		}
		if l.item < 0 && l.target == nil {
			continue // the blank row above the heading
		}
		b.scrollTo(n)
		b.goal = f
		for _, s := range b.spans {
			if b.lines[s.from].sec == f {
				p.chosen = s.item
				return
			}
		}
		p.followSight()
		return
	}
}

// section is the one that is in sight. At the end of the text the last ones are
// never in the first row, so it is the one that was gone to there.
func (p *Pane) section() fold {
	b := p.laid()
	switch {
	case b.goal != noFold:
		return b.goal
	case b.top < len(b.lines):
		return b.lines[b.top].sec
	}
	return about
}

// Sections is a row with the names of the sections of the whole, w cells wide. A
// press on one, given to PressBody, goes there.
func (p *Pane) Sections(w int) (draw.Line, draw.Places) {
	if p.ready == nil {
		return p.pen.Fit(draw.Line{}, w, p.theme.Plain.Ground), nil
	}
	at := p.section()
	row := func(apart text.Line) (draw.Line, draw.Places) {
		var out draw.Line
		var places draw.Places
		for n, f := range []fold{about, checks, comments} {
			on, ink := p.theme.Plain, p.theme.Plain.Faint
			if f == at {
				on, ink = p.theme.Selected, p.theme.Selected.Text
			}
			run := func(t text.Line, ink color.Color, bold bool) draw.Run {
				return draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: on.Ground, Bold: bold}}
			}
			name := map[fold]text.Line{about: text.Const("about"), checks: text.Const("checks"), comments: text.Const("comments")}[f]
			runs := []draw.Run{run(apart, ink, false), run(name, ink, f == at)}
			t := p.ready.PR.Tally
			switch {
			case f == checks && t.Failed > 0:
				runs = append(runs, run(text.Concat(text.Const(" ✗"), text.Int(t.Failed)), on.Deleted, true))
			case f == checks && t.Pending > 0:
				runs = append(runs, run(text.Concat(text.Const(" ◌"), text.Int(t.Pending)), on.Modified, true))
			case f == comments:
				runs = append(runs, run(text.Concat(text.Const(" "), text.Int(p.saidCount())), ink, false))
			}
			l := p.pen.Line(append(runs, run(apart, ink, false))...)
			if n > 0 {
				out = draw.Join(out, draw.Blank(1, p.theme.Plain.Ground))
			}
			if x := out.Width(); x < w {
				places = append(places, draw.Place{X: x, W: min(l.Width(), w-x), H: 1, Target: sectionTarget{f}, Small: true})
			}
			out = draw.Join(out, l)
		}
		return out, places
	}
	l, places := row(text.Const("  "))
	if l.Width() > w {
		l, places = row(text.Const(" "))
	}
	return p.pen.Fit(l, w, p.theme.Plain.Ground), places
}

// pressWhole does what a press on a row of the whole asks for. What it folds or
// unfolds stays in the row of the screen it was in, and the rest of a message
// begins where the row was that stood for it.
func (p *Pane) pressWhole(t madeTarget) Did {
	b := p.laid()
	if t.n >= len(b.lines) || b.lines[t.n].target != t.of {
		return Nothing // it is another text by now
	}
	l := b.lines[t.n]
	if l.item >= 0 {
		p.chosen = l.item
	}
	nth, y := 0, t.n-b.top // of the rows that do the same
	for _, l := range b.lines[:t.n] {
		if l.target == t.of {
			nth++
		}
	}
	switch of := t.of.(type) {
	case actTarget:
		return of.did
	case foldTarget:
		p.toggle(of.f)
	case openTarget:
		id := p.ready.items[l.item].ID
		b.open[id] = !b.open[id]
	case longTarget:
		b.long[of.key] = !b.long[of.key]
	default:
		return Nothing
	}
	p.redo()
	p.laid()
	for n, l := range b.lines {
		if long, ok := t.of.(longTarget); ok && b.long[long.key] {
			break
		}
		if l.target != t.of {
			continue
		}
		b.scrollTo(n - y)
		if nth--; nth < 0 {
			break
		}
	}
	p.scrolled()
	return Toggled
}

// pressAct chooses the item of a button, and tells what the button is for.
func (p *Pane) pressAct(t actTarget) Did {
	for n, i := range p.ready.items {
		if i.ID == t.id {
			p.chosen = n
			return t.did
		}
	}
	return Nothing
}

// openWhole is Open for the chosen item in the whole.
func (p *Pane) openWhole(open bool) bool {
	b := p.laid()
	s := b.spanOf(p.chosen)
	if s == nil || open && !s.shut || !open && !s.opened {
		return false
	}
	b.open[p.ready.items[p.chosen].ID] = open
	for _, key := range s.long {
		b.long[key] = open
	}
	p.redo()
	p.laid()
	return true
}
