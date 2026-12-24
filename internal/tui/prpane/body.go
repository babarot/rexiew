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
	top   int
	// folds tells that there is something in the text to fold and unfold.
	folds bool

	// open are the items whose folded parts are shown, and left is where one was
	// in the text of each, both by ID.
	open map[string]bool
	left map[string]anchor

	// These are for the whole. long are the long messages that are shown to their
	// end.
	spans []span
	long  map[string]bool

	picked pick.Choice
}

// line is a row of the text. The part it is of, such as one comment, and its
// number there find it again after the pull request was read again or the width
// changed.
type line struct {
	draw.Line
	anchor
	copied
	links  draw.Places
	target any // nil for one that is only text

	// In the whole: the item it is of, or -1, how it looks when the item is
	// chosen, if that is another way, and its buttons. When words is not 0, only
	// so many cells of its text are pressed for target.
	item  int
	lit   draw.Line
	acts  draw.Places
	words int
}

type anchor struct {
	part string
	n    int
}

// openTarget is a part of the text that is folded, or its summary.
type openTarget struct{}

// SetBodySize gives the text its size, inside of its frame, with the scrollbar.
func (p *Pane) SetBodySize(width, height int, narrow bool) {
	b := &p.body
	width, height = max(width, 0), max(height, 0)
	if width == b.width && narrow == b.narrow {
		if height == b.height {
			return
		}
		b.height = height
		if b.lines != nil {
			b.scrollTo(b.top)
			if b.narrow && p.ready != nil {
				p.followSight()
			}
		}
		return
	}
	p.keepPlace()
	b.lines = nil // or they would tell the place in the other form
	if narrow != b.narrow {
		delete(b.left, wholePlace) // it begins at the item that is chosen
	}
	b.width, b.height, b.narrow = width, height, narrow
	p.redo()
}

// keepPlace notes where one is in the text on the screen.
func (p *Pane) keepPlace() {
	if p.ready != nil && p.body.top < len(p.body.lines) {
		p.body.left[p.placeKey()] = p.body.lines[p.body.top].anchor
	}
}

// placeKey is the key in body.left of the text on the screen.
func (p *Pane) placeKey() string {
	if p.body.narrow {
		return wholePlace
	}
	return p.ready.items[p.chosen].ID
}

// redo has the text made anew when it is needed next.
func (p *Pane) redo() {
	p.keepPlace()
	p.body.lines = nil
}

// laid has the lines of the text made, at the place one was in them.
func (p *Pane) laid() *body {
	b := &p.body
	if b.lines != nil || p.ready == nil {
		return b
	}
	if b.narrow {
		b.lines, b.spans = p.whole()
		top := 0
		if at, ok := b.left[wholePlace]; ok {
			top = b.find(at)
		}
		if s := b.spanOf(p.chosen); top == 0 && s != nil && b.left[wholePlace].part != b.lines[0].part {
			top = s.from
		}
		b.scrollTo(top)
		p.followSight()
		return b
	}
	i := p.ready.items[p.chosen]
	b.folds = false
	w := &writer{p: p, open: b.open[i.ID], on: p.theme.Plain}
	w.indent, w.width = 2, max(min(b.width-1-3, widest), 1)
	switch i.Kind {
	case Description:
		w.description(p.ready.PR)
	case Check:
		w.check(i.Check)
	case Thread:
		w.thread(i.Thread)
	case Comment:
		w.part = "comment"
		w.comment(i.Comment.Author, i.Comment.Created, text.Line{}, i.Comment.Body, i.Comment.Hidden)
	case Review:
		w.part = "review"
		w.comment(i.Review.Author, i.Review.Created, said(i.Review.Says), i.Review.Body, false)
	}
	b.lines, b.folds = w.lines, w.folds
	b.scrollTo(b.find(b.left[i.ID]))
	p.checkPick()
	return b
}

// find is the row that is at, or else the one that is nearest above it in the same
// part, or the first.
func (b *body) find(at anchor) (top int) {
	for n, l := range b.lines {
		if l.part == at.part && l.n <= at.n {
			top = n
		}
	}
	return top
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

// Body is the text of the chosen item, to be scrolled.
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

// Folds reports whether the text has parts that can be folded, and whether they
// are open now.
func (p *Pane) Folds() (has, open bool) {
	i, ok := p.Chosen()
	if !ok {
		return false, false
	}
	if p.body.narrow {
		s := p.laid().spanOf(p.chosen)
		return s != nil && s.folds, s != nil && !s.shut
	}
	return p.laid().folds, p.body.open[i.ID]
}

// Open shows all that is folded in the text, or folds it again, and reports
// whether that changed anything.
func (p *Pane) Open(open bool) bool {
	if p.body.narrow {
		return p.ready != nil && p.openWhole(open)
	}
	has, now := p.Folds()
	if !has || open == now {
		return false
	}
	p.body.open[p.ready.items[p.chosen].ID] = open
	p.redo()
	p.laid()
	return true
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
	case openTarget:
		_, open := p.Folds()
		p.Open(!open)
		return Toggled
	case rowTarget:
		b := p.laid()
		if t.n >= len(b.lines) {
			break
		}
		if b.narrow {
			switch item := b.lines[t.n].item; {
			case item < 0:
			case item != p.chosen:
				p.chosen = item
			case t.link == "" && p.openLong(t.n):
				return Toggled
			}
			break
		}
		if at, ok := b.spot(p.pen, t.n, t.x+h.X); ok {
			b.picked.Start(at)
		}
	}
	return Nothing
}

// BodyView draws the text of the chosen item, or on a narrow screen of all.
func (p *Pane) BodyView() draw.View {
	b := p.laid()
	v := p.pen.Rows(b.bar(), b.width, p.theme, barTarget{}, func(n, _ int) (draw.Line, any) {
		target := b.lines[n].target
		switch {
		case target == nil || b.lines[n].words > 0:
			target = rowTarget{n: n}
		case b.narrow:
			target = madeTarget{n, target}
		}
		if l := &b.lines[n]; b.narrow && l.item == p.chosen && l.lit.Width() > 0 {
			return l.lit, target
		}
		return b.drawn(p.pen, n), target
	})
	for n := b.top; n < min(b.top+b.height, len(b.lines)); n++ {
		l := &b.lines[n]
		v.Places = append(v.Places, l.acts.Move(0, n-b.top)...)
		if l.words > 0 {
			v.Places = append(v.Places, draw.Place{X: l.at, Y: n - b.top, W: l.words, H: 1, Target: madeTarget{n, l.target}, Small: true})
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
	folds bool

	// These are for the whole: that it is it, the item that is written, or -1,
	// what the parts of it are told from those of others by, and that it is in
	// a box, whose edge add draws.
	all   bool
	item  int
	in    string
	box   bool
	spans []span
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
	c.row.X, c.row.Left, c.at = c.row.X+w.indent, c.row.Left+w.indent, c.at+w.indent
	made := line{Line: draw.Join(draw.Blank(w.indent, w.on.Ground), l), anchor: w.next(), copied: c, links: links.Move(w.indent, 0), target: target, item: w.item}
	if w.box {
		l = w.p.pen.Fit(l, w.width, w.on.Ground)
		made.Line, made.lit = w.both(func(edge draw.Style) draw.Line {
			side := func(t text.Line) draw.Line { return w.p.pen.Line(draw.Run{Text: t, Style: edge}) }
			return draw.Join(side(text.Const("│ ")), l, side(text.Const(" │")))
		})
	}
	w.lines = append(w.lines, made)
}

// next is the anchor of the row that is added next.
func (w *writer) next() anchor {
	part, n := w.part, 0
	if w.all {
		part = w.in + "\x00" + part
	}
	if k := len(w.lines); k > 0 && w.lines[k-1].part == part {
		n = w.lines[k-1].n + 1
	}
	return anchor{part, n}
}

func (w *writer) run(t text.Line, ink color.Color) draw.Run {
	return draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: w.on.Ground}}
}

func (w *writer) blank() { w.put(draw.Line{}, nil) }

// say puts a sentence of rexiew's own, broken between words. It can have a name
// in it that someone else chose, such as a title. So what does not fit in the
// first row is set in, or it could be made to look like the next sentence.
func (w *writer) say(t text.Line, s draw.Style) { w.sayLink(t, s, "") }

// sayLink is say for a sentence that is a link, unless link is empty.
func (w *writer) sayLink(t text.Line, s draw.Style, link string) {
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
		var links draw.Places
		if link != "" {
			links = draw.Places{{X: at, W: row.Width() - at, H: 1, Target: link}}
		}
		w.add(row, copied{row: r, at: at}, links, nil)
	}
}

func (w *writer) rule() {
	w.add(w.p.pen.Line(w.run(text.Const("─").Repeat(w.width), w.p.theme.Border)), copied{none: true}, nil, nil)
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

func (w *writer) description(pr *forge.PR) {
	w.head(pr)
	w.rule()
	w.descr(pr.Body)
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

func (w *writer) check(c *forge.Check) {
	in := w.on
	w.part = "check"
	w.say(c.Name, draw.Style{Ink: in.Text, Bold: true})
	if c.Workflow != (text.Line{}) {
		w.say(text.Concat(text.Const("in "), c.Workflow), draw.Style{Ink: in.Faint})
	}
	mark, ink := resultMark(c.Result, in)
	word := map[forge.Result]text.Line{forge.Failed: text.Const("failed"), forge.Passed: text.Const("passed"), forge.Skipped: text.Const("skipped")}[c.Result]
	apart := text.Const(" in ")
	if word == (text.Line{}) {
		word, apart = text.Const("running"), text.Const(" for ")
	}
	words := text.Concat(mark, text.Const(" "), word)
	if took, ok := c.Took(w.p.now); ok {
		words = text.Concat(words, apart, seconds(took))
	}
	w.say(words, draw.Style{Ink: ink, Bold: true})
	if c.Summary.Text != (text.Prose{}) {
		w.blank()
		w.part = "summary"
		w.message(c.Summary)
		w.part = "address"
	}
	if c.URL != (forge.Link{}) {
		w.blank()
		w.sayLink(c.URL.Line(), draw.Style{Ink: in.Faint}, c.URL.String())
	}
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

func (w *writer) thread(t *forge.Thread) {
	in := w.on
	w.part = "head"
	w.say(where(t, false), draw.Style{Ink: in.Name, Bold: true})
	if words := standing(t); words != (text.Line{}) {
		w.say(words, draw.Style{Ink: in.Modified})
	}
	for _, c := range t.Code {
		w.code(c)
	}
	w.said(t, func(first bool) {
		if first {
			w.blank()
		} else {
			w.rule()
		}
	})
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
	w.folds = true
	if w.all {
		s := &w.spans[len(w.spans)-1]
		s.folds, s.shut, s.opened = true, s.shut || !w.open, s.opened || w.open
	}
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
