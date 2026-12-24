package prpane

import (
	"image/color"
	"slices"
	"time"

	"github.com/babarot/rexiew/internal/forge"
	"github.com/babarot/rexiew/internal/highlight"
	"github.com/babarot/rexiew/internal/markdown"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/mdrow"
	"github.com/babarot/rexiew/internal/tui/pick"
	"github.com/babarot/rexiew/internal/tui/theme"
)

// widest is how wide text is laid out at most: longer rows are hard to read.
const widest = 100

type body struct {
	width, height int
	narrow        bool

	lines []line // nil when they are to be made anew
	spans []span
	top   int

	// at is the place one is at, and settled the top of the text that it gave.
	// While that is still the top, at stays: a row of another width begins
	// elsewhere, and from one width to the next the text would creep away.
	at      anchor
	settled int
	// begins is that the chosen item began in sight when the text was there last.
	begins bool

	// open are the items whose folded parts are shown, by ID, and long the long
	// messages that are shown to their end.
	open map[string]bool
	long map[string]bool

	picked pick.Choice
	// again is the row that was pressed of the item that was chosen already, or
	// -1. When the mouse is released there, it was a click.
	again int
	// pressed is the row of the screen that was pressed last.
	pressed int
}

// line is a row of the text. Its place finds it again after the pull request was
// read again or the width changed.
type line struct {
	draw.Line
	anchor
	copied
	links  draw.Places
	target any // nil for one that is only text

	// item is the one it is of, or -1. lit is how it looks when that is chosen, if
	// that is another way, and litAt what at is then.
	item  int
	lit   draw.Line
	litAt int
	acts  draw.Places // its buttons
	words int         // when not 0, only so many cells of its text are pressed for target
}

// anchor is a place in the text: the part it is in, such as one comment, how many
// bytes of that are above, which says the same at every width, and how many rows,
// which tells rows without text apart.
type anchor struct {
	part     string
	above, n int
}

// boxEdge is the left edge of a box.
const boxEdge = "│ "

// openTarget is a part of the text that is folded, or its summary.
type openTarget struct{}

// SetBodySize gives the text its size, inside of its frame, with the scrollbar.
// Narrow is for a screen without the information beside it, which is in the text
// then.
func (p *Pane) SetBodySize(width, height int, narrow bool) {
	b := &p.body
	width, height = max(width, 0), max(height, 0)
	if width == b.width && narrow == b.narrow {
		if height == b.height {
			return
		}
		b.begins = b.lines != nil && p.beginsInSight()
		b.height = height
		if b.lines != nil {
			b.scrollTo(b.top)
			p.keepChosen()
		}
		return
	}
	p.redo()
	b.width, b.height, b.narrow = width, height, narrow
}

// redo has the text made anew when it is needed next, at the place one is at.
func (p *Pane) redo() {
	b := &p.body
	if b.lines == nil {
		return
	}
	if b.top != b.settled {
		b.at = b.lines[b.top].anchor
	}
	b.begins = p.beginsInSight()
	b.lines = nil
}

// laid has the lines of the text made, at the place one was in them, or at the
// chosen item when that is gone.
func (p *Pane) laid() *body {
	b := &p.body
	if b.lines != nil || p.ready == nil {
		return b
	}
	b.lines, b.spans = p.whole()
	top, ok := b.find(b.at)
	if s := b.spanOf(p.chosen); !ok && s != nil {
		top = s.from
	}
	b.scrollTo(top)
	if !ok || b.top != top {
		b.at = b.lines[b.top].anchor
	}
	b.settled = b.top
	p.keepChosen()
	p.checkPick()
	return b
}

// beginsInSight reports whether the first row of the chosen item is in sight.
func (p *Pane) beginsInSight() bool {
	b := &p.body
	s := b.spanOf(p.chosen)
	return s != nil && s.from >= b.top && s.from < b.top+b.height
}

// keepChosen is after the text got another form. The chosen item is still to be
// seen when it was before, also when there are fewer rows, or it went down as what
// is above it takes more of them.
func (p *Pane) keepChosen() {
	b := &p.body
	if b.begins && !p.beginsInSight() {
		if s := b.spanOf(p.chosen); s != nil {
			b.scrollTo(s.from)
		}
	}
	p.followSight()
}

// find is the row that is at, or else the last one of the same part that begins no
// later. ok is false when there is none.
func (b *body) find(at anchor) (top int, ok bool) {
	for n, l := range b.lines {
		if l.anchor == at {
			return n, true
		}
		if l.part == at.part && l.above <= at.above {
			top, ok = n, true
		}
	}
	return top, ok
}

func said(d forge.Decision) text.Line {
	switch d {
	case forge.Approved:
		return text.Const("approved")
	case forge.ChangesRequested:
		return text.Const("requested changes")
	}
	return text.Line{}
}

func (b *body) bar() draw.Bar { return draw.Bar{Top: b.top, Room: b.height, Total: len(b.lines)} }

func (b *body) scrollTo(top int) { b.top = b.bar().To(top) }

// Body is the text for the keys that move in it.
type Body struct{ p *Pane }

// Body is the text, to be scrolled.
func (p *Pane) Body() Body { return Body{p} }

// Down scrolls n rows down, or up when n is below 0.
func (b Body) Down(n int) {
	t := b.p.laid()
	t.scrollTo(t.top + n)
	b.p.scrolled()
}

// Page scrolls n times the height, less a row to go on reading from.
func (b Body) Page(n int) { b.Down(n * max(b.p.body.height-1, 1)) }

// HalfPage scrolls by half of the height.
func (b Body) HalfPage(n int) { b.Down(n * max((b.p.body.height+1)/2, 1)) }

// Folds reports whether the chosen item has parts that can be folded, and whether
// they are open now.
func (p *Pane) Folds() (has, open bool) {
	s := p.laid().spanOf(p.chosen)
	return s != nil && s.folds, s != nil && !s.shut
}

// PressBody does what a press at a place of the last BodyView asks for.
func (p *Pane) PressBody(h draw.Hit) Did {
	p.Unpick()
	switch t := h.Target.(type) {
	case barTarget:
		b := p.laid()
		b.scrollTo(b.bar().Press(h))
		p.scrolled()
		return Scrolled
	case madeTarget:
		return p.pressWhole(t)
	case actTarget:
		return p.pressAct(t)
	case leadsTarget:
		return Leads
	case changesTarget:
		return Compares
	case rowTarget:
		return p.pressRow(t, h.X)
	}
	return Nothing
}

// pressRow chooses the item of a row. What is long in it is shown by a press on it
// when it is chosen already: at once on a narrow screen, where a press is a tap.
// On a wide one text can be chosen from there on, so it is when the mouse is
// released, and nothing was.
func (p *Pane) pressRow(t rowTarget, x int) Did {
	b := p.laid()
	if t.n >= len(b.lines) {
		return Nothing
	}
	item, y := b.lines[t.n].item, t.n-b.top
	again, twice := item >= 0 && item == p.chosen && t.link == "", y == b.pressed
	if item >= 0 {
		p.chosen = item
	}
	b.pressed = y
	if b.narrow {
		if again && p.openLong(t.n) {
			return Toggled
		}
		return Nothing
	}
	if at, ok := b.spot(p.pen, t.n, t.x+x); ok {
		b.picked.Start(at)
	}
	if !again {
		return Nothing
	}
	b.again = t.n
	if !twice {
		return Nothing
	}
	return Again
}

// BodyView draws the text.
func (p *Pane) BodyView() draw.View {
	b := p.laid()
	v := p.pen.Rows(b.bar(), b.width, p.theme, barTarget{}, func(n, _ int) (draw.Line, any) {
		target := b.lines[n].target
		switch {
		case target == nil || b.lines[n].words > 0:
			target = rowTarget{n: n}
		default:
			target = madeTarget{n, target}
		}
		return b.drawn(p.pen, n, p.chosen), target
	})
	for n := b.top; n < min(b.top+b.height, len(b.lines)); n++ {
		l := &b.lines[n]
		v.Places = append(v.Places, l.acts.Move(0, n-b.top)...)
		if l.words > 0 {
			v.Places = append(v.Places, draw.Place{X: l.row.X, Y: n - b.top, W: l.words, H: 1, Target: madeTarget{n, l.target}, Small: true})
		}
		for _, l := range b.lines[n].links {
			if l.W = min(l.W, b.width-1-l.X); l.W > 0 {
				l.Y = n - b.top
				dest, _ := l.Target.(string)
				l.Target = rowTarget{n: n, x: l.X, link: dest}
				v.Places = append(v.Places, l)
			}
		}
	}
	return v
}

// writer makes the lines of a text.
type writer struct {
	p             *Pane
	on            theme.Surface
	indent, width int
	open          bool

	part  string
	lines []line
	spans []span

	item int    // the one that is written, or -1
	in   string // what its parts are told from those of others by
	box  bool   // it is in a box, whose edge add draws
}

// put adds a row, all of which is text, or none when it is there for something
// else than to be read.
func (w *writer) put(l draw.Line, target any) {
	parts := make([]text.Line, len(l.Runs()))
	for i, r := range l.Runs() {
		parts[i] = r.Text
	}
	w.add(l, copied{row: pick.Whole(text.Concat(parts...), 0), none: target != nil}, nil, target)
}

// add adds a row with the text and the links it has, which are where they are
// in l.
func (w *writer) add(l draw.Line, c copied, links draw.Places, target any) {
	before := w.indent
	if w.box {
		before = len(boxEdge)
	}
	c.row.X, c.row.Left, c.at = c.row.X+w.indent, c.row.Left+w.indent, c.at+before
	made := line{Line: draw.Join(draw.Blank(w.indent, w.on.Ground), l), anchor: w.next(), copied: c, links: links.Move(w.indent, 0), target: target, item: w.item, litAt: c.at}
	if c.row.Glue == markdown.Space {
		made.above++ // the blank that was there
	}
	if w.box {
		l = w.p.pen.Fit(l, w.width, w.on.Ground)
		made.Line, made.lit = w.both(func(edge draw.Style) draw.Line {
			side := func(t text.Line) draw.Line { return w.p.pen.Line(draw.Run{Text: t, Style: edge}) }
			return draw.Join(side(text.Const(boxEdge)), l, side(text.Const(" │")))
		})
	}
	w.lines = append(w.lines, made)
}

// next is the anchor of the row that is added next.
func (w *writer) next() anchor {
	next := anchor{part: w.in + "\x00" + w.part}
	if k := len(w.lines); k > 0 && w.lines[k-1].part == next.part {
		last := &w.lines[k-1]
		next.above, next.n = last.above+len(last.row.Text.String()), last.n+1
	}
	return next
}

func (w *writer) run(t text.Line, ink color.Color) draw.Run {
	return draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: w.on.Ground}}
}

func (w *writer) blank() { w.put(draw.Line{}, nil) }

// say puts a sentence of rexiew's own, broken between words. It can have a name
// in it that someone else chose, such as a title. So what does not fit in the
// first row is set in, or it could be made to look like the next sentence.
func (w *writer) say(t text.Line, s draw.Style) {
	s.Ground = w.on.Ground
	hang := min(2, w.width/4)
	said := w.p.pen.WrapWords(t, w.width-hang)
	for n, r := range pick.Broken(t, said, 0) {
		l, at := said[n], 0
		row := w.p.pen.Line(draw.Run{Text: l, Style: s})
		if n > 0 {
			row = draw.Join(draw.Blank(hang, w.on.Ground), row)
			r.X, r.Left, at = hang, hang, hang
		}
		w.add(row, copied{row: r, at: at}, nil, nil)
	}
}

// flow puts parts one after another, and those that have no room in the next row.
func (w *writer) flow(parts ...[]draw.Run) {
	var now draw.Line
	for _, p := range parts {
		l := w.p.pen.Fit(w.p.pen.Line(p...), min(w.p.pen.Line(p...).Width(), w.width), w.on.Ground)
		if now.Width() > 0 && now.Width()+2+l.Width() > w.width {
			w.put(now, nil)
			now = draw.Line{}
		}
		if now.Width() > 0 {
			now = draw.Join(now, draw.Blank(2, w.on.Ground))
		}
		now = draw.Join(now, l)
	}
	if now.Width() > 0 {
		w.put(now, nil)
	}
}

func (w *writer) descr(b forge.Body) {
	w.part = "body"
	if b.Text == (text.Prose{}) || !w.message(b) {
		w.say(text.Const("No description"), draw.Style{Ink: w.on.Faint})
	}
}

// head is what the pull request is, and what is wrong with it.
func (w *writer) head(pr *forge.PR) {
	in := w.on
	w.part = "head"
	w.say(pr.Title, draw.Style{Ink: in.Text, Bold: true})
	word, ink := StateWord(pr.State, in)
	state := w.run(text.Concat(text.Const("● "), word), ink)
	state.Bold = true
	branches := []draw.Run{w.run(pr.Head, in.Heading), w.run(text.Const(" → "), in.Faint), w.run(pr.Base, in.Heading)}
	by := text.Concat(text.Const("by "), pr.Author)
	if !pr.Created.IsZero() {
		by = text.Concat(by, text.Const(" · "), draw.Age(pr.Created, w.p.now))
	}
	w.flow([]draw.Run{state}, branches, []draw.Run{w.run(by, in.Faint)})
	if w.p.trouble != (text.Line{}) {
		w.say(text.Concat(text.Const("not up to date: "), w.p.trouble), draw.Style{Ink: in.Deleted})
	}
	bad := func(t text.Line) { w.say(t, draw.Style{Ink: in.Deleted}) }
	if pr.State == forge.Open || pr.State == forge.Draft {
		if n := pr.Tally.Failed; n > 0 {
			bad(text.Concat(text.Int(n), text.Const(" of "), text.Int(pr.Tally.Total()), text.Const(" checks failed")))
		}
		if pr.Merge == forge.MergeConflicts {
			bad(text.Concat(text.Const("conflicts with "), pr.Base))
		}
		if pr.Decision == forge.ChangesRequested {
			bad(text.Const("changes requested"))
		}
		if n := pr.Unpushed; pr.UnpushedKnown && n > 0 {
			what := text.Const(" commits not pushed")
			if n == 1 {
				what = text.Const(" commit not pushed")
			}
			w.say(text.Concat(text.Int(n), what), draw.Style{Ink: in.Modified})
		}
		if pr.HeadCommit != "" && !pr.HeadHere {
			w.say(text.Const("the PR has commits not fetched here"), draw.Style{Ink: in.Modified})
		}
	}
	if t := unread(pr.Unread); t != (text.Line{}) {
		w.say(text.Concat(text.Const("not read: "), t), draw.Style{Ink: in.Faint})
	}
	if t := leftOut(pr.More); t != (text.Line{}) {
		w.say(text.Concat(text.Const("left out: up to "), t), draw.Style{Ink: in.Faint})
	}
}

// StateWord is the state of a pull request, with its color.
func StateWord(s forge.State, in theme.Surface) (text.Line, color.Color) {
	switch s {
	case forge.Draft:
		return text.Const("draft"), in.Faint
	case forge.Merged:
		return text.Const("merged"), in.Name
	case forge.Closed:
		return text.Const("closed"), in.Deleted
	}
	return text.Const("open"), in.Added
}

func unread(parts []forge.Part) text.Line {
	var out text.Line
	for i, p := range parts {
		if i > 0 {
			out = text.Concat(out, text.Const(", "))
		}
		out = text.Concat(out, partName(p))
	}
	return out
}

func leftOut(m forge.More) text.Line {
	var out text.Line
	for _, l := range []struct {
		n    int
		what text.Line
	}{{m.Comments, text.Const(" comments")}, {m.Threads, text.Const(" threads")}, {m.Reviews, text.Const(" reviews")}} {
		if l.n <= 0 {
			continue
		}
		if out != (text.Line{}) {
			out = text.Concat(out, text.Const(", "))
		}
		out = text.Concat(out, text.Int(l.n), l.what)
	}
	return out
}

// seconds is how long something took.
func seconds(d time.Duration) text.Line {
	s := int(d / time.Second)
	switch {
	case s < 60:
		return text.Concat(text.Int(s), text.Const("s"))
	case s < 3600:
		return text.Concat(text.Int(s/60), text.Const("m"), two(s%60), text.Const("s"))
	}
	return text.Concat(text.Int(s/3600), text.Const("h"), two(s/60%60), text.Const("m"))
}

func two(n int) text.Line {
	if n < 10 {
		return text.Concat(text.Const("0"), text.Int(n))
	}
	return text.Int(n)
}

// said is what was said in a thread. apart is called before each comment, to set
// it off from what is above.
func (w *writer) said(t *forge.Thread, apart func(first bool)) {
	for n, c := range t.Comments {
		apart(n == 0)
		w.part = idOf("said ", c.URL, c.Author.String()+c.Created.String())
		w.comment(c.Author, c.Created, text.Line{}, c.Body, c.Hidden)
		if n == 0 && t.More > 0 {
			w.part += " more"
			apart(false)
			w.say(moreAnswers(t.More), draw.Style{Ink: w.on.Faint, Italic: true})
		}
	}
}

func moreAnswers(n int) text.Line {
	if n == 1 {
		return text.Const("… 1 more answer that was not read")
	}
	return text.Concat(text.Const("… "), text.Int(n), text.Const(" more answers that were not read"))
}

// standing is how a thread stands, when it is not simply open and on a line.
func standing(t *forge.Thread) text.Line {
	var out text.Line
	add := func(s text.Line) {
		if out != (text.Line{}) {
			out = text.Concat(out, text.Const(" · "))
		}
		out = text.Concat(out, s)
	}
	if t.Resolved {
		add(text.Const("resolved"))
	}
	switch {
	case t.Outdated:
		add(text.Const("outdated: the line has changed since"))
	case t.Path == (forge.Path{}):
		add(text.Const("its file is not one of this repository"))
	case t.Line <= 0:
		add(text.Const("on the whole file"))
	case t.Removed:
		add(text.Const("on a removed line"))
	}
	return out
}

// code is a line of the diff a thread is on.
func (w *writer) code(c forge.Code) {
	kind := theme.LineSame
	mark := text.Const("  ")
	switch c.Mark {
	case '+':
		kind, mark = theme.LineAdded, text.Const("+ ")
	case '-':
		kind, mark = theme.LineDeleted, text.Const("- ")
	}
	on, _ := w.p.theme.Line(kind, false)
	l := w.p.pen.Line(draw.Run{Text: mark, Style: draw.Style{Ink: on.Faint, Ground: on.Ground}},
		draw.Run{Text: c.Text, Style: draw.Style{Ink: on.Text, Ground: on.Ground}})
	w.add(w.p.pen.Fit(l, w.width, on.Ground), copied{row: pick.Whole(c.Text, 2), at: 2}, nil, nil)
}

// comment is who said something and when, and what.
func (w *writer) comment(author text.Line, at time.Time, did text.Line, b forge.Body, hidden bool) {
	in := w.on
	name := w.run(author, in.Heading)
	name.Bold = true
	runs := []draw.Run{name}
	if did != (text.Line{}) {
		runs = append(runs, w.run(text.Concat(text.Const(" "), did), in.Text))
	}
	if !at.IsZero() {
		runs = append(runs, w.run(text.Concat(text.Const(" · "), draw.Age(at, w.p.now)), in.Faint))
	}
	w.flow(runs)
	w.words(did, b, hidden)
}

// words is what a comment says. did is what it does besides, which is enough when
// it says nothing.
func (w *writer) words(did text.Line, b forge.Body, hidden bool) {
	in := w.on
	if hidden {
		w.canFold()
		words := text.Const("▸ hidden on the forge")
		if w.open {
			words = text.Const("▾ hidden on the forge")
		}
		w.put(w.p.pen.Fit(w.p.pen.Line(w.run(words, in.Heading)), w.width, in.Ground), openTarget{})
		if !w.open {
			return
		}
	}
	if b.Text == (text.Prose{}) {
		if did == (text.Line{}) {
			w.say(text.Const("(no text)"), draw.Style{Ink: in.Faint})
		}
		return
	}
	if !w.message(b) {
		w.say(text.Const("(nothing to see)"), draw.Style{Ink: in.Faint})
	}
}

// canFold notes that what is written now has something to fold.
func (w *writer) canFold() {
	s := &w.spans[len(w.spans)-1]
	s.folds, s.shut, s.opened = true, s.shut || !w.open, s.opened || w.open
}

// message is a text that someone else wrote, with a bar at its left. It reports
// whether there was anything to see.
func (w *writer) message(b forge.Body) bool {
	first := len(w.lines)
	defer func() { w.shorten(first) }()
	bar := w.p.pen.Line(w.run(text.Const("│ "), w.p.theme.Border))
	if w.box { // set in is enough there, and lighter
		bar = draw.Blank(2, w.on.Ground)
	}
	inside := max(w.width-bar.Width(), 1)
	wide := bar.Width()
	put := func(l draw.Line, r pick.Row, links draw.Places, target any) {
		r.X, r.Left = wide, wide
		w.add(draw.Join(bar, w.p.pen.Fit(l, min(l.Width(), inside), w.on.Ground)), copied{row: r, at: len(bar.Plain())}, links, target)
	}
	cut, seen := b.Cut, false
	t := w.p.ready.texts[b.Text]
	if t == nil || t.doc == nil {
		for _, l := range b.Text.Lines() {
			seen = true
			if l == (text.Line{}) {
				put(draw.Line{}, pick.Row{}, nil, nil)
			}
			rows := w.p.pen.WrapWords(l, inside)
			for n, r := range pick.Broken(l, rows, 0) {
				put(w.p.pen.Line(w.run(rows[n], w.on.Text)), r, nil, nil)
			}
		}
	} else {
		cut = cut || t.doc.Cut
		folds := t.doc.Folds()
		if folds {
			w.canFold()
		}
		rows := mdrow.Layout(t.doc, inside, w.open, w.p.pen)
		for n := range t.doc.Blocks {
			block := &t.doc.Blocks[n]
			lines := rows.Of(n)
			if len(lines) == 0 {
				continue
			}
			if seen && block.Gap {
				put(draw.Line{}, pick.Row{}, nil, nil)
			}
			seen = true
			paint := mdrow.Painter{Pen: w.p.pen, Theme: w.p.theme, Code: func(i int) highlight.Lines {
				if i < len(t.code[n]) {
					return t.code[n][i]
				}
				return nil
			}}
			for _, r := range lines {
				var target any
				if folds && slices.ContainsFunc(r.Runs, func(r markdown.Run) bool { return r.Kind == markdown.Summary }) {
					target = openTarget{}
				}
				put(paint.Row(block, r, w.on), pick.Markdown(r, 0), mdrow.Links(w.p.pen, r).Move(wide, 0), target)
			}
		}
	}
	if cut {
		w.say(text.Const("… truncated"), draw.Style{Ink: w.on.Faint, Italic: true})
	}
	return seen || cut
}
