package tui

import (
	"image/color"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/babarot/rexiew/internal/comment"
	"github.com/babarot/rexiew/internal/send"
	"github.com/babarot/rexiew/internal/text"
	"github.com/babarot/rexiew/internal/tui/draw"
	"github.com/babarot/rexiew/internal/tui/keymap"
)

const (
	listedWidth = 76 // columns of the list of comments, with its frame
	// whereWide and whereNarrow are the columns that tell the lines.
	whereWide, whereNarrow = 14, 6
	// partWide and partNarrow are those for a comment that was sent.
	partWide, partNarrow = 18, 10
)

// commentsPopup is the list of all comments, file by file, and below them what
// was sent.
type commentsPopup struct {
	m     *model
	items []comment.Item
	sends int // how many there were
	at    int // what is chosen: a comment, or past those a send, the latest first
	// clicks are those on a comment, by its ID. The second one goes to it.
	clicks twice[string]

	sight         draw.Sight
	width, height int
}

// listedTarget is a comment in the list.
type listedTarget struct{ id string }

// sentTarget is a send in the list, by its number from the latest.
type sentTarget struct{ n int }

// openComments opens the list, on the comment the cursor is on or the next
// one.
func (m *model) openComments() tea.Cmd {
	if m.set.Len() == 0 && m.out.history.Len() == 0 {
		return m.say(text.Const("no comments yet"))
	}
	m.looking.due = true // what they are compared with may have moved
	p := &commentsPopup{m: m, items: m.set.List(m.list.Paths()), sends: m.out.history.Len()}
	m.openPopup(p)
	if m.current() {
		c, _ := m.diff.Cursor()
		for _, b := range m.page.Boxes { // from the top down
			if m.lost[b.ID] {
				continue
			}
			if c.Comment == b.ID || c.Comment == "" && b.To >= c.Row {
				p.choose(b.ID)
				break
			}
		}
	}
	return nil
}

func (p *commentsPopup) choose(id string) bool {
	i := slices.IndexFunc(p.items, func(i comment.Item) bool { return i.ID == id })
	if i >= 0 {
		p.at = i
	}
	return i >= 0
}

// reload takes the comments and the sends as they are now, and reports whether
// there are any.
func (p *commentsPopup) reload() bool {
	it, onItem := p.item()
	fromLast := p.len() - p.at
	p.items, p.sends = p.m.set.List(p.m.list.Paths()), p.m.out.history.Len()
	switch {
	case !onItem:
		p.at = p.len() - fromLast // a new send comes before the others
	case !p.choose(it.ID) && len(p.items) > 0:
		p.at = min(p.at, len(p.items)-1)
	case len(p.items) == 0:
		p.at = 0
	}
	p.at = max(min(p.at, p.len()-1), 0)
	return p.len() > 0
}

func (p *commentsPopup) len() int { return len(p.items) + p.sends }

// item is the comment that is chosen, when one is.
func (p *commentsPopup) item() (comment.Item, bool) {
	if p.at >= len(p.items) {
		return comment.Item{}, false
	}
	return p.items[p.at], true
}

// sent is the number of the send that is chosen, when one is.
func (p *commentsPopup) sent() (int, bool) {
	n := p.at - len(p.items)
	return n, n >= 0 && n < p.sends
}

func (p *commentsPopup) keys() keymap.Place { return keymap.InComments }

func (p *commentsPopup) hints() []hint {
	h := func(a keymap.Action, what text.Line) hint { return p.m.hint(a, p.keys(), what) }
	if p.m.asking.what == askListed {
		return []hint{h(keymap.Delete, text.Const("delete")), h(keymap.Escape, text.Const("keep"))}
	}
	var send hint
	if n := len(p.items); n > 0 && !p.m.noAgent() {
		send = h(keymap.Send, p.m.tapWords(text.Concat(text.Const("send "), text.Int(n)),
			text.Concat(text.Const("tap again to send "), text.Int(n))))
	}
	if _, ok := p.sent(); ok {
		return []hint{h(keymap.Copy, text.Const("copy again")), send, h(keymap.Escape, text.Const("close"))}
	}
	return []hint{h(keymap.Enter, text.Const("jump")), h(keymap.Edit, text.Const("edit")),
		h(keymap.Delete, text.Const("delete")), send, h(keymap.Copy, text.Const("copy")), h(keymap.Escape, text.Const("close"))}
}

func (p *commentsPopup) do(a keymap.Action) tea.Cmd {
	asked := p.m.asking
	p.m.unask()
	p.clicks.stop()
	it, _ := p.item()
	id := it.ID
	if n, ok := p.sent(); ok {
		switch a {
		case keymap.Copy:
			return p.m.copySent(p.m.out.history.At(n))
		case keymap.Enter, keymap.Edit, keymap.Delete:
			return p.m.say(text.Const("sent: it is not here to change"))
		}
	}
	switch a {
	case keymap.Escape:
		if asked.what == askListed {
			return p.m.say(text.Const("kept the comment"))
		}
		p.m.closePopup()
	case keymap.Quit, keymap.Comments:
		p.m.closePopup()
	case keymap.Send, keymap.SendTo:
		if len(p.items) > 0 {
			p.m.closePopup()
		}
		return p.m.startSend(a == keymap.SendTo)
	case keymap.Copy:
		p.m.closePopup()
		return p.m.copyComments()
	case keymap.Enter:
		return p.m.goTo(id, false)
	case keymap.Edit:
		return p.m.goTo(id, true)
	case keymap.Delete:
		again := question{what: askListed, id: id}
		if asked == again {
			return p.m.remove(id)
		}
		return p.m.ask(again)
	default:
		move(p, a)
	}
	return nil
}

func (p *commentsPopup) Down(n int) { p.at = min(max(p.at+n, 0), p.len()-1) }

func (p *commentsPopup) Page(n int) { p.Down(n * max(p.height-1, 1)) }

func (p *commentsPopup) HalfPage(n int) { p.Down(n * max(p.height/2, 1)) }

func (p *commentsPopup) press(h draw.Hit) (tea.Cmd, bool) {
	p.m.unask()
	t, ok := h.Target.(listedTarget)
	if !ok || !p.choose(t.id) {
		p.clicks.stop()
		if t, ok := h.Target.(sentTarget); ok && t.n < p.sends {
			p.at = len(p.items) + t.n
		}
		return nil, false
	}
	cmd, second := p.clicks.click(t.id)
	if second {
		cmd = p.m.goTo(t.id, false)
	}
	return cmd, false
}

func (p *commentsPopup) wheel(any) wheeled {
	return listWheel(func(by int) tea.Cmd {
		p.clicks.stop()
		p.Down(by)
		return nil
	})
}

// place is a fifth down the screen.
func (p *commentsPopup) place(rows int) area {
	need := max(min(len(p.rows()), rows-6), 1) + 2
	if p.m.narrow() {
		return area{0, 2, p.m.width, max(min(need, rows-2), 0)}
	}
	w := min(listedWidth, p.m.width-8)
	y := max(rows/5, 1)
	y = max(min(y, rows-need), 0)
	return area{(p.m.width - w) / 2, y, w, min(need, rows-y)}
}

func (p *commentsPopup) arrange(w, h int) {
	p.width, p.height = max(w, 0), max(h, 0)
	p.fit()
}

// fit keeps the rows within the popup, and what is chosen in sight.
func (p *commentsPopup) fit() {
	rows := p.rows()
	at := slices.Index(rows, listedRow{n: p.at})
	head := at
	if at > 0 && rows[at-1].kind != chooseRow {
		head--
	}
	p.sight.KeepBoth(len(rows), p.height, head, at)
}

// listedRow is a row of the list.
type listedRow struct {
	kind rowKind
	// n is what is chosen on the row, or for a fileRow the first comment of the
	// file and for a partRow the send it is of.
	n    int
	part int // the comment of a send
}

type rowKind uint8

const (
	chooseRow rowKind = iota // a comment or a send
	fileRow
	blankRow
	sentHead
	partRow // a comment that was sent
)

// rows are the comments below their files, and the sends below those.
func (p *commentsPopup) rows() []listedRow {
	out := make([]listedRow, 0, len(p.items)*2)
	for i, it := range p.items {
		if i == 0 || p.items[i-1].Place.Path != it.Place.Path {
			out = append(out, listedRow{kind: fileRow, n: i})
		}
		out = append(out, listedRow{n: i})
	}
	if p.sends == 0 {
		return out
	}
	if len(out) > 0 {
		out = append(out, listedRow{kind: blankRow})
	}
	out = append(out, listedRow{kind: sentHead})
	for n := range p.sends {
		out = append(out, listedRow{n: len(p.items) + n})
		for i := range p.m.out.history.At(n).Comments {
			out = append(out, listedRow{partRow, n, i})
		}
	}
	return out
}

func (p *commentsPopup) view() ([]draw.Run, []draw.Line, draw.Places) {
	words := text.Concat(text.Const("Comments ("), text.Int(len(p.items)), text.Const(")"))
	if p.sends > 0 {
		words = text.Concat(words, text.Const(" · sent "), text.Int(p.sends))
	}
	rows := p.rows()
	var lines []draw.Line
	var places draw.Places
	for y := 0; y < p.height && p.sight.Top+y < len(rows); y++ {
		var target any
		switch r := rows[p.sight.Top+y]; {
		case r.kind == fileRow:
			lines = append(lines, p.file(p.items[r.n].Place.Path))
		case r.kind == blankRow:
			lines = append(lines, draw.Line{})
		case r.kind == sentHead:
			lines = append(lines, p.m.noteRow(text.Const("sent  until rexiew quits")))
		case r.kind == partRow:
			lines, target = append(lines, p.part(p.m.out.history.At(r.n).Comments[r.part])), sentTarget{r.n}
		case r.n < len(p.items):
			lines, target = append(lines, p.row(r.n)), listedTarget{p.items[r.n].ID}
		default:
			n := r.n - len(p.items)
			lines, target = append(lines, p.send(n)), sentTarget{n}
		}
		if target != nil {
			places = append(places, draw.Place{Y: y, W: p.width, H: 1, Target: target})
		}
	}
	return p.m.popupTitle(words), lines, places
}

// send is the row of a send, by its number from the latest.
func (p *commentsPopup) send(n int) draw.Line {
	s := p.m.out.history.At(n)
	on, mark := p.m.rowOn(p.at == len(p.items)+n)
	run := func(t text.Line, ink color.Color, bold bool) draw.Run {
		return draw.Run{Text: t, Style: draw.Style{Ink: ink, Ground: on.Ground, Bold: bold}}
	}
	return p.m.fullRow(on, p.width, run(mark, on.Frame, true), run(text.Concat(text.Const(" "), clock(s.At)), on.Faint, false),
		run(text.Concat(text.Const("  → "), s.To), on.Text, false),
		run(text.Concat(text.Const("  "), p.m.count(len(s.Comments))), on.Faint, false))
}

// part is the row of a comment that was sent.
func (p *commentsPopup) part(c send.SentComment) draw.Line {
	column := partWide
	if p.m.narrow() {
		column = partNarrow
	}
	s := c.Where.String()
	at := c.Where.Slice(strings.LastIndexByte(s, '/')+1, len(s))
	pad := text.Const(" ").Repeat(max(column-p.m.pen.Width(at), 0))
	return p.m.noteRow(text.Concat(text.Const("   "), at, pad, text.Const(" "), c.First))
}

func (p *commentsPopup) file(path string) draw.Line {
	in, n := p.m.theme.Plain, 0
	for _, i := range p.items {
		if i.Place.Path == path {
			n++
		}
	}
	count := p.m.pen.Line(draw.Run{Text: text.Concat(text.Const("  "), text.Int(n)), Style: draw.Style{Ink: in.Faint, Ground: in.Ground}})
	name := p.m.pen.Line(draw.Run{Text: text.Name(path), Style: draw.Style{Ink: in.Text, Ground: in.Ground, Bold: true}})
	name = p.m.pen.Fit(name, min(name.Width(), max(p.width-2-count.Width(), 1)), in.Ground)
	return draw.Join(draw.Blank(1, in.Ground), name, count)
}

func (p *commentsPopup) row(i int) draw.Line {
	it := p.items[i]
	on, mark := p.m.rowOn(i == p.at)
	var runs []draw.Run
	add := func(t text.Line, s draw.Style) {
		s.Ground = on.Ground
		runs = append(runs, draw.Run{Text: t, Style: s})
	}
	column := whereWide
	if p.m.narrow() {
		column = whereNarrow
	}
	lines := linesOf(it.Place.Range)
	add(text.Const(" "), draw.Style{})
	runs[0].Ground = p.m.theme.Plain.Ground
	add(mark, draw.Style{Ink: on.Frame, Bold: true})
	add(text.Concat(text.Const(" "), lines, text.Const(" ").Repeat(max(column-p.m.pen.Width(lines), 0))), draw.Style{Ink: on.Faint})
	if n := p.m.elsewhere(it); n != (text.Line{}) {
		add(text.Concat(text.Const(" "), n, text.Const(" ·")), draw.Style{Ink: on.Faint, Italic: true})
	}
	if it.Place.Stale {
		add(text.Const(" stale"), draw.Style{Ink: on.Modified, Bold: true})
	}
	if p.m.looking.unseen[it.ID] {
		add(text.Const(" not looked at ·"), draw.Style{Ink: on.Modified, Italic: true})
	}
	if p.m.asking == (question{what: askListed, id: it.ID}) {
		k := p.m.settings.Keys.Hint(keymap.Delete, p.keys())
		add(text.Concat(text.Const(" "), text.Clean(k).Line(), text.Const(" again to delete ·")), draw.Style{Ink: on.Modified, Bold: true})
	}
	add(text.Concat(text.Const(" "), firstLine(it.Text)), draw.Style{Ink: on.Text})
	return draw.Join(p.m.pen.Fit(p.m.pen.Line(runs...), max(p.width-1, 0), on.Ground), draw.Blank(min(1, p.width), p.m.theme.Plain.Ground))
}

// elsewhere is where a comment is to be seen when it is not in what is on the
// screen, and empty when it is there.
func (m *model) elsewhere(i comment.Item) text.Line {
	if i.ShownIn(m.seen()) && (m.has(i.Place.Path) || m.inClosed(i.Place.Path)) {
		return text.Line{}
	}
	if v, ok := m.homeOf(i); ok {
		return text.Concat(text.Const("in "), m.viewWords(v))
	}
	return text.Const("not among the changes")
}

// homeOf is where a comment that is not in what is on the screen is to be seen:
// where it was written, or else in the Files tab, which has every line there is
// now. ok is false when it is nowhere.
func (m *model) homeOf(i comment.Item) (v comment.View, ok bool) {
	v = i.Code.View
	files := v.Scope == comment.Files
	switch {
	case i.Place.Gone || files && m.tab == filesTab:
		return comment.View{}, false
	case files || m.tab == changesTab && v == m.view:
		return comment.View{Scope: comment.Files}, i.Code.Now()
	}
	return v, scopeOf(v) != nil
}

// viewWords is viewName, but for a turn before the last one.
func (m *model) viewWords(v comment.View) text.Line {
	if v.Scope == comment.LastTurn && v != m.lastTurn() {
		return text.Const("an earlier turn")
	}
	return viewName(v)
}

// goTo puts the cursor on a comment, in whichever file it is, and opens it to
// be changed when edit is set. For one that is not in what is on the screen, the
// view it was written in is read first.
func (m *model) goTo(id string, edit bool) tea.Cmd { return m.toComment(trip{id: id, edit: edit}) }

// toComment is goTo for a trip that may be on its way already.
func (m *model) toComment(t trip) tea.Cmd {
	i, ok := m.set.Get(t.id)
	if !ok {
		return nil
	}
	if m.lost[t.id] && m.state != nil { // without any changes there is no place to wait for
		return m.placing()
	}
	t.stage, t.spot = arriving, spot{path: i.Place.Path}
	if m.elsewhere(i) != (text.Line{}) {
		v, ok := m.homeOf(i)
		if !ok {
			return m.notHere(i)
		}
		return m.headFor(v, t)
	}
	m.leavePull()
	if m.inClosed(t.path) {
		return m.openTo(t)
	}
	m.list.ShowFile(t.path)
	m.closePopup()
	m.inList = false
	m.begin(t)
	if cmd := m.follow(); cmd != nil {
		return cmd
	}
	return m.arrive()
}

// headFor goes to another tab or view for a comment. landed goes on from there.
func (m *model) headFor(v comment.View, t trip) tea.Cmd {
	m.leavePull()
	m.closePopup()
	m.inList = false
	t.stage = reading
	switch {
	case v.Scope == comment.Files:
		return m.switchTab(filesTab, t)
	case m.tab == filesTab:
		cmd := m.switchTab(changesTab, t)
		return tea.Batch(cmd, m.lookFor(v))
	}
	m.begin(t)
	return m.lookFor(v)
}

func (m *model) notHere(i comment.Item) tea.Cmd {
	return m.say(text.Concat(text.Name(i.Place.Path), text.Const(" is not among the changes: its lines cannot be shown")))
}

// landed goes on to the comment that another scope or tab was opened for, once
// what it shows is here. Where the comment is can be known better by now. Update
// calls it after every message.
func (m *model) landed() tea.Cmd {
	if m.trip.stage != reading || m.loading() ||
		m.tab == changesTab && (m.running || m.pending != nil || m.unplaced && m.state != nil) {
		return nil
	}
	t := m.trip
	i, ok := m.set.Get(t.id)
	switch {
	case !ok || m.over != nil: // something else was opened meanwhile
		m.cancel()
		return nil
	case m.elsewhere(i) != (text.Line{}):
		// Its lines can be as they were before, and be no change any more.
		if m.tab == changesTab && i.Code.Now() && !i.Place.Gone {
			return m.headFor(comment.View{Scope: comment.Files}, t)
		}
		cmd := m.notHere(i)
		m.cancel()
		return cmd
	}
	cmd := tea.Batch(m.toComment(t), m.say(text.Concat(text.Const("went to "), m.viewWords(m.seen()))))
	if m.trip.n == t.n { // there is no way to it after all
		m.cancel()
	}
	if t.typed && !m.trip.typed { // the message is another one by now
		m.dropTyped()
	}
	return cmd
}
